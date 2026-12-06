# weibo-assistant

微博群聊监听与提醒服务。程序使用 Chrome 登录态，通过 Chrome DevTools Protocol 接收微博群聊消息，写入 PostgreSQL，并按照通知规则异步发送企业微信提醒。

## 目录

- [主要功能](#主要功能)
- [运行架构](#运行架构)
- [环境要求](#环境要求)
- [本地运行](#本地运行)
- [常用配置](#常用配置)
- [消息补偿与回溯](#消息补偿与回溯)
- [Linux 部署](#linux-部署)
- [API 与健康检查](#api-与健康检查)

## 主要功能

- 持久化微博登录态；登录失效时通过企业微信发送二维码，也可在网页异常提示中点击“登录”刷新并展示二维码，扫码后自动恢复监听。
- 实时解析群聊文本和图片消息，补全图片地址并统一入库；受保护图片由后端使用微博登录态代理，HEIC 自动转换为 JPEG。
- 企业微信图片通知会将微博缩略图地址转换为 `imageType=origin` 原图并完整转交中转服务；压缩、文件回退和大小降级统一由 `wework-send` 处理。
- 启动补偿、断线补漏和指定时间范围的历史消息回溯。
- 数据库唯一键去重，避免实时监听与历史同步产生重复消息和通知。
- 按群聊、发送人和消息类型配置通知规则；消息列表支持按正文关键词模糊搜索。
- 企业微信通知通过 outbox 异步投递，支持失败重试和状态记录。
- 消息列表、实时更新、通知管理、每日消息统计和 CSV/JSON/Markdown 导出。
- 健康检查、Prometheus 指标、结构化日志和 systemd 常驻部署。
- 可选的 Codex CLI 每日群聊摘要：北京时间 08:00 汇总前一天消息；2026-12-01 起网页显示文字卡片，企微发送文字，较早日报保留图片。

## 运行架构

```text
微博群聊页 -> monitor -> PostgreSQL -> 企业微信中转服务
                           |
浏览器前端 <- server（静态页面、API、WebSocket、图片代理）
```

生产环境推荐运行两个长期进程，它们来自同一个 `weibo-assistant` 可执行文件：

| 进程 | 职责 | 默认端口 |
| --- | --- | --- |
| `server` | Vue 静态页面、API、浏览器 WebSocket、图片代理、健康检查和指标 | `6001` |
| `monitor` | Chrome 登录、消息监听、历史同步和通知投递 | 无 |

## 环境要求

- Go `1.26+`
- PostgreSQL
- Chrome 或 Chromium
- Node.js 和 pnpm，仅用于构建或开发前端
- Linux 生产环境：systemd `240+`、logrotate；显示微博 HEIC 图片还需 `libheif-examples`
- 企业微信消息中转服务，用于消息提醒和登录二维码通知

## 本地运行

1. 创建配置：

```bash
cp .env.example .env
```

至少填写 PostgreSQL 连接串：

```env
DATABASE_URL=postgresql://用户名:密码@127.0.0.1:5432/weibo_data
```

本机同时访问统一 server 和 Vite 时，还应把 `.env.example` 中的生产 Origin 改成本机地址：

```env
APP_ENV=development
CORS_ALLOWED_ORIGINS=http://localhost:6001,http://localhost:6002
```

需要企业微信通知时，再填写：

```env
WEWORK_RELAY_URL=http://中转服务地址:5001
WEWORK_RELAY_API_KEY=
WEWORK_RELAY_TOUSER=
```

2. 安装前端依赖、生成 server 必需的静态目录并执行数据库迁移：

```bash
pnpm --dir frontend install
pnpm --dir frontend run build
go run ./cmd/weibo-assistant migrate
```

3. 在三个终端分别启动 monitor、统一 server 和 Vite：

```bash
go run ./cmd/weibo-assistant monitor
```

```bash
go run ./cmd/weibo-assistant server
```

```bash
VITE_API_BASE=http://localhost:6001 pnpm --dir frontend run dev
```

本地开发页面地址为 `http://localhost:6002/weibo/`。当前 Vite 构建的 base 固定为 `/weibo/`；直连 `http://localhost:6001/` 虽能返回 HTML，但不会剥离静态资源的 `/weibo/` 前缀，不作为本地页面入口。生产页面应按后文部署文档通过 Nginx 将 `/weibo/` 代理到 server。

首次启动或登录失效时，如果已配置企业微信中转，monitor 会发送提示和二维码；也可以使用网页异常条中的“登录”按钮。使用微博 App 扫码后，monitor 会自动选择目标群并开始监听；登录态保存在 `WEIBO_PROFILE_DIR`，默认目录为 `.weibo-profile`。

配置企业微信中转后，monitor 启动和正常退出时会发送“微博群聊monitor已开启/已关闭”。Linux 文字消息不添加环境前缀，其他系统保留“【测试】”；图片消息不添加前缀。

群聊消息的企业微信文字模板在 [`template/group_message.txt`](template/group_message.txt) 和 [`template/group_image.txt`](template/group_image.txt)。monitor 生成新通知时读取文件，修改模板无需重新编译；已入队通知保留原内容。变量和适用范围见 [`template/README.md`](template/README.md)。

## 常用配置

完整字段、推荐配置值和说明见 [.env.example](./.env.example)；代码内建默认值以 `internal/config/config.go` 为准。

| 配置 | 说明 |
| --- | --- |
| `APP_ENV` | 运行环境；`production` 会关闭开发消息接口 |
| `DATABASE_URL` | PostgreSQL 连接串，必填 |
| `BACKEND_BIND_ADDRESS` / `BACKEND_PORT` | API 监听地址和端口，默认 `0.0.0.0:6001` |
| `CORS_ALLOWED_ORIGINS` | 允许访问 API 和 WebSocket 的完整 Origin，多个值使用逗号分隔；未配置时默认仅允许本机或内网且端口为 `BACKEND_PORT` 的来源 |
| `WEIBO_PROFILE_DIR` | Chrome 登录态目录，默认 `.weibo-profile` |
| `HEADLESS` | 是否无头运行 Chrome，服务器建议设为 `true` |
| `CHROME_EXECUTABLE` | Chrome/Chromium 路径；留空时自动查找 |
| `CHROME_DEBUG_PORT` | CDP 本机端口，默认 `9222` |
| `TARGET_GROUP_ID` / `TARGET_GROUP_NAME` | monitor 只采集的目标群聊，同时用于环境变量默认通知规则；优先使用稳定 ID |
| `TARGET_SENDER_USER` | 默认通知规则匹配的发送人 ID |
| `TARGET_WEIBO_USER_ID` / `TARGET_WEIBO_TIME_GAP` | 监听该用户发布的原创和转发微博；成功后每隔指定分钟查询一次，默认 20 分钟；留空 UID 则关闭 |
| `WEWORK_RELAY_*` | 企业微信中转地址、鉴权密钥和接收人 |
| `HEALTH_CHECK_INTERVAL_SECONDS` | monitor 心跳间隔，默认 `60` 秒 |
| `MONITOR_STALE_AFTER_SECONDS` | 心跳超时阈值，默认 `180` 秒 |
| `LOG_LEVEL` | `debug`、`info`、`warn` 或 `error` |

生产环境只有 server 对外监听 `BACKEND_BIND_ADDRESS:BACKEND_PORT`，前端静态文件与 API 共用该端口。通过反向代理部署时，`CORS_ALLOWED_ORIGINS` 必须包含页面的完整 Origin。API 当前没有应用层鉴权，不应直接暴露到公网。

## 消息补偿与回溯

实时 WebSocket 负责低延迟接收，微博历史接口负责补偿遗漏消息。四种任务都由 monitor 执行：

| 模式 | 触发方式 | 通知策略 |
| --- | --- | --- |
| `startup` | monitor 启动后自动追到数据库已有的最新消息 | 不通知 |
| `recovery` | 微博 WebSocket 断开、登录失效后恢复时，从本地最后一条消息起自动补漏 | 新消息命中规则时通知 |
| `manual` | 前端“消息回溯”或消息列表向上加载到本地边界 | 不通知 |
| `daily_gap` | 每天北京时间 03:00 检查昨天 07:00 至今天 02:59 的每个整点小时；没有普通消息的连续小时合并回溯 | 每个回溯任务成功或失败都发企业微信提醒，发送失败会重试 |

历史消息和实时消息共用 `dedupe_key` 唯一约束，不会重复入库。手动回溯可指定起始时间和可选结束时间，任务进度通过 WebSocket 更新；任务显示“等待 monitor”时，应检查 monitor 服务和微博登录态。

WebSocket 短时间内反复关闭或历史回溯接口失败时，monitor 会主动用微博历史接口校验会话；消息连接仍正常时，不因单独的 HTTP 鉴权失败刷新聊天页。自动补漏会越过已保存的消息，追溯到断线前本地最后一条消息。图片元数据接口返回 HTTP 403 时，同一张图会在首次失败后重试 3 次；仍返回 403 则重启 monitor。重启设置 30 分钟冷却，避免持续 403 形成循环，图片任务随后继续等待解析。

“微博群聊监听中”仅表示当前群聊 WebSocket 已完成握手或确实收到消息帧；刚接入已有连接但尚未观察到消息帧时显示“微博消息连接待确认”，已观察到的连接断开时显示“微博消息连接已断开”。凌晨巡检以消息发送时间统计普通消息，系统事件不计数。服务错过 03:00 启动时会补做当天巡检；每天的完成记录保存在数据库中。

## 关注用户微博发布

配置 `TARGET_WEIBO_USER_ID` 后，monitor 复用当前 Chrome 登录态查询该用户的原创和转发微博。首次成功抓取保存最近记录作为基线，不推送旧帖；之后每隔 `TARGET_WEIBO_TIME_GAP` 分钟抓取，失败时每分钟重试。新帖按微博 ID 去重写入 `weibo_posts`，长微博补取全文，再由 Codex 根据 [`template/weibo_post_prompt.txt`](template/weibo_post_prompt.txt) 生成摘要，套用 [`template/weibo_post_message.txt`](template/weibo_post_message.txt) 通过现有 `WEWORK_RELAY_*` 配置发送企微。发送失败会重试，正文较长时分段发送。单条微博和 AI 输出未经市场数据核验，股票候选仅供进一步研究。

微博卡片上的“重新生成分析”会为该条微博重新排队 AI 分析，完成后替换页面中的分析内容；已发送的企微通知不会重复发送。

侧栏把每位已采集微博的关注人作为独立条目，与群聊并列，显示微博昵称和头像。右侧展示该账号最近 100 条微博，包含原创或转发原文及已有的 AI 总结；打开时定位到最新一条，向上滚动查看旧帖。“查看历史”可按日期打开已保存微博；“微博回溯”会用当前 Chrome 登录态向更早的微博页继续抓取，每次最多 5 页，结果写入数据库，不补发历史企微通知，也不为旧微博生成 AI 总结。新微博的企微通知仍按通知模板生成 AI 总结。

## Linux 部署

所有命令都在项目根目录执行。

首次部署：

```bash
cp .env.example .env
# 编辑 .env

./scripts/build-linux.sh
./bin/weibo-assistant migrate

sudo APP_DIR="$HOME/repos/weibo-assistant" \
  RUN_USER="$(id -un)" \
  RUN_GROUP="$(id -gn)" \
  ENABLE_NOW=true \
  ./scripts/install-systemd.sh
```

`build-linux.sh` 会同时生成 Go 可执行文件 `bin/weibo-assistant` 和 Vue 静态文件 `frontend/dist`。生产环境由 systemd 运行构建结果，不使用 `go run` 或 Vite 开发服务器。

更新部署：

```bash
cd ~/repos/weibo-assistant

git pull
./scripts/build-linux.sh
./bin/weibo-assistant migrate
sudo systemctl restart weibo-assistant-server.service \
  weibo-assistant-monitor.service
```

查看状态和日志：

```bash
./scripts/systemd-status.sh
./scripts/systemd-logs.sh monitor
```

完整说明见 [systemd 长期运行与日志](./docs/systemd长期运行与日志.md)。

当前前端构建固定使用 `/weibo/` base。要正常加载静态资源和调用 API，请按部署文档配置 `/weibo/` 反向代理；不要把直连 `6001/` 当作生产页面地址。

## API 与健康检查

| 接口 | 用途 |
| --- | --- |
| `GET /livez` | API 进程存活检查，不访问外部依赖 |
| `GET /readyz` | 检查数据库和 monitor 心跳，异常时返回 `503` |
| `GET /healthz` | 与 `/readyz` 相同的兼容入口 |
| `GET /metrics` | Prometheus 指标 |
| `GET /api/media/image` | 通过已登录微博会话代理聊天图片，HEIC 自动转换为 JPEG |
| `GET /api/daily-digests` | 列出已有群聊日报的日期，按日期倒序 |
| `GET /api/daily-digests/{date}` | 从数据库读取结构化日报，供网页渲染文字卡片 |
| `GET /api/weibo-posts` | 读取目标关注人的微博原文和 AI 总结状态 |
| `GET /api/weibo-posts/authors` / `GET /api/weibo-posts/days` | 列出已采集的关注人和指定账号有微博的日期 |
| `GET/POST /api/weibo-posts/history-sync` | 查看或提交指定账号的微博回溯任务 |
| `POST /api/daily-digests/{date}/send` | 从数据库读取文字稿并发送企微 |
| `GET/PUT /api/daily-digests/{date}/state` | 本机日报脚本读取或保存数据库中的摘要、卡片和文字稿 |
| `POST /api/daily-digests/{date}/mark-sent` | 本机日报脚本在企微发送成功后记录发送状态 |
| `GET /api/monitor/status` | monitor、登录态和最后消息状态 |
| `POST /api/monitor/login-qr` | 重载 monitor 登录页并返回最新登录二维码 PNG；仅在登录失效时可用 |
| `GET /api/groups` | 群聊列表 |
| `GET /api/messages` | 消息列表 |
| `GET/POST /api/groups/{id}/history-sync` | 查询或创建消息回溯任务 |
| `GET/POST /api/notification-rules` | 查询或创建通知规则 |
| `PATCH/DELETE /api/notification-rules/{id}` | 更新或归档通知规则 |
| `GET /api/notification-outbox` | 查询通知投递队列及失败状态 |
| `GET /api/notification-events` | 通知事件和投递状态 |

示例：

```bash
curl http://localhost:6001/readyz
curl 'http://localhost:6001/api/messages?limit=50&includeRaw=false'
```

## 每日群聊摘要

`scripts/daily-digest.py` 从本地 `server` 的完整消息导出接口读取目标群前一天（北京时间 00:00–24:00）的消息，使用 `codex exec` 归纳话题。日报日期是生成和发送的日期，例如 12 月 1 日日报对应 11 月 30 日 00:00 至 12 月 1 日 00:00 前的消息；`--date` 也指定日报日期。金融投资、健康养生、社会热点、学习提升使用固定栏目名称，有内容时展示；其他栏目按当天内容灵活增加。没有实质讨论的栏目不展示，不编造内容。普通结婚通知和祝福不进入日报。日报以结构化 JSON 和企微文字稿保存在数据库中，网页用 HTML/CSS 卡片展示。文字摘要通过现有 `WEWORK_RELAY_*` 配置发送给 `WEWORK_RELAY_TOUSER`；此字段必须明确设置，脚本不会向全员发送。

日报的归纳规则和企微文字格式分别在 [`template/daily_digest_prompt.txt`](template/daily_digest_prompt.txt)、[`template/daily_digest_text.txt`](template/daily_digest_text.txt)，修改说明见 [`template/README.md`](template/README.md)。

如果本机 Codex 需要 HTTP 代理，在 `~/.config/weibo-assistant/digest-network.env` 中设置 `http_proxy`、`https_proxy`、`all_proxy` 和 `no_proxy`；该文件由 systemd 用户服务读取，权限应为 `600`。代理应在机器启动后持续可用。

先登录 Codex CLI，并试运行（不会发送企微）：

```bash
python3 scripts/daily-digest.py --dry-run
```

日报摘要、网页卡片数据、企微文字稿和发送记录保存在 PostgreSQL 的 `daily_digests` 表中。2026 年 12 月 1—4 日的文字日报已从旧文件导入数据库；旧图片日报不再在网页展示。确认 `--dry-run` 打印的文字后安装用户定时器：

网页日报使用文字卡片，不依赖 `pictures/weibo-daily/` 目录。

```bash
install -Dm644 deploy/systemd/weibo-assistant-digest.service ~/.config/systemd/user/weibo-assistant-digest.service
install -Dm644 deploy/systemd/weibo-assistant-digest.timer ~/.config/systemd/user/weibo-assistant-digest.timer
mkdir -p ~/.local/share/systemd/timers
touch ~/.local/share/systemd/timers/stamp-weibo-assistant-digest.timer
systemctl --user daemon-reload
systemctl --user enable --now weibo-assistant-digest.timer
systemctl --user list-timers weibo-assistant-digest.timer
```

同一天重复运行时，已成功发送的日报不会重发；中转服务对每日每段文字使用固定的幂等键。检查执行日志：`journalctl --user -u weibo-assistant-digest.service -n 100`。
