# 企业微信消息模板

`group_message.txt` 用于群聊文字等非图片消息，`group_image.txt` 用于群聊图片消息的文字提示。monitor 在产生新通知时读取模板；修改文件后，新产生的通知会使用新内容，不需要重新编译。已经进入通知队列的消息仍保留入队时的文字。

可用变量：`{{.Sender}}`（发送人名称或 UID）、`{{.SentAt}}`（消息时间）、`{{.Content}}`（消息正文，仅非图片消息）。当前正文最多保留 1500 个字符。

这两个文件只控制群聊即时通知。

关注用户的微博发布通知使用 `weibo_post_message.txt`；可用变量为 `{{.Author}}`（发布人）、`{{.PublishedAt}}`（北京时间的发博时间）、`{{.Original}}`（原创正文，转发时还包含被转发微博的正文）、`{{.AISummary}}`（AI 分析）和 `{{.URL}}`（微博链接）。`weibo_post_prompt.txt` 是 AI 读取微博原文后的分析规则。修改后，新生成的微博通知会读取新文件；已经生成并进入重试队列的文字保持原样。

每日群聊日报另有两个模板：

- `daily_digest_prompt.txt`：Codex 归纳群聊内容时使用的规则。修改后，尚未发送的日报在下次生成时会重新归纳；已发送日报不会自动重发。
- `daily_digest_text.txt`：企微日报文字稿的标题、时间范围、正文位置和页脚。变量为 `$date`（日报日期）、`$source_date`（消息日期）、`$group`（群名）、`$count`（消息数）、`$part`（多段消息的序号）和 `$sections`（按栏目整理的正文）。需要显示 `$` 时写 `$$`。修改后需重新运行日报脚本才会生成新的文字稿；已有的日报文字文件不会自动改变。

日报的栏目分组和 1800 字节企微消息分段仍由 `scripts/daily-digest.py` 处理。网页日报卡片的结构在 `frontend/src/components/DailyDigestDialog.vue`，样式在 `frontend/src/styles.css`。
