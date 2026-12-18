<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import { CalendarOutlined, DownOutlined, ExportOutlined, HistoryOutlined, MenuOutlined, ReloadOutlined, UpOutlined } from '@ant-design/icons-vue'
import { message as antMessage } from 'ant-design-vue'
import HistoryCalendarDialog from './HistoryCalendarDialog.vue'
import ScrollToLatestButton from './ScrollToLatestButton.vue'
import { avatarDisplayURL, getWeiboPostBackfill, getWeiboPostPoll, listWatchedWeiboPostDays, listWatchedWeiboPosts, reanalyzeWatchedWeiboPost, startWeiboPostBackfill, startWeiboPostPoll, type WatchedWeiboAuthor, type WatchedWeiboPost, type WeiboPostBackfill } from '../api'
import { avatarColor, initials } from '../utils/presentation'
import { weiboContentSegments, type WeiboContentSegment } from '../utils/weiboContent'

const emit = defineEmits<{ openSidebar: [] }>()
const PAGE_SIZE = 20

const props = defineProps<{ author: WatchedWeiboAuthor }>()
const headerExpanded = ref(false)
const previewURL = ref('')
const posts = ref<WatchedWeiboPost[]>([])
const loading = ref(true)
const loadingOlder = ref(false)
const hasMore = ref(true)
const refreshing = ref(false)
const polling = ref(false)
const error = ref('')
const scrollRef = ref<HTMLElement | null>(null)
const followingLatest = ref(true)
const newPostCount = ref(0)
const historyDate = ref('')
const historyDays = ref<string[]>([])
const historyOpen = ref(false)
const backfill = ref<WeiboPostBackfill | null>(null)
const backfillSubmitting = ref(false)
const reanalysisSubmitting = ref<number | null>(null)
const reanalysisPendingIds = new Set<number>()
let postsTimer: number | undefined
let backfillTimer: number | undefined
let reanalysisTimer: number | undefined
let disposed = false
let requestInFlight = false
let queuedRefresh: 'manual' | 'silent' | null = null

type SummarySection = { title: string; body: string }
type IndustryItem = { name: string; detail: string }

function summarySections(summary: string): SummarySection[] {
  const sections: SummarySection[] = []
  let current: SummarySection | null = null
  for (const line of summary.split('\n')) {
    const match = line.match(/^(原文大意|相关行业|股票候选|可考虑买入的候选（需核验）|风险与待核验)[：:]\s*(.*)$/)
    if (match) {
      if (current && current.title !== '原文大意' && current.title !== '风险与待核验') sections.push(current)
      const title = match[1] === '可考虑买入的候选（需核验）' ? '股票候选' : match[1]!
      current = title === '风险与待核验' ? null : { title, body: match[2] || '' }
    } else if (current) {
      current.body += `${current.body ? '\n' : ''}${line}`
    }
  }
  if (current && current.title !== '原文大意' && current.title !== '风险与待核验') sections.push(current)
  return sections
}

function industryItems(body: string): IndustryItem[] {
  return body.split(/\n|(?<=[。、])(?=[^：:\n。]{2,24}[：:])/u)
    .map((line) => line.trim().replace(/^[-•]\s*/, '').replace(/^[、。]\s*/, ''))
    .filter(Boolean)
    .map((line) => {
      const separator = line.search(/[：:]/u)
      return separator < 0
        ? { name: line, detail: '' }
        : { name: line.slice(0, separator).trim(), detail: line.slice(separator + 1).trim() }
    })
}

function candidateItems(body: string): IndustryItem[] {
  return body.split('\n')
    .map((line) => line.trim().replace(/^[-•]\s*/, ''))
    .filter(Boolean)
    .map((line) => {
      const separator = line.search(/\s*[—–]\s*/u)
      return separator < 0
        ? { name: '', detail: line }
        : { name: line.slice(0, separator).trim(), detail: line.slice(separator).replace(/^[\s—–]+/u, '').trim() }
    })
}

function nearBottom(element: HTMLElement) {
  return element.scrollHeight - element.scrollTop - element.clientHeight < 80
}

function firstVisiblePost(element: HTMLElement) {
  const viewportTop = element.getBoundingClientRect().top
  for (const card of element.querySelectorAll<HTMLElement>('[data-post-id]')) {
    const rect = card.getBoundingClientRect()
    if (rect.bottom > viewportTop) return { id: card.dataset.postId, offset: rect.top - viewportTop }
  }
  return null
}

function updateScrollPosition() {
  const element = scrollRef.value
  if (!element) return
  followingLatest.value = nearBottom(element)
  if (followingLatest.value) newPostCount.value = 0
  if (!followingLatest.value && element.scrollTop <= 80) void loadOlderPosts()
}

function scrollToLatest() {
  const element = scrollRef.value
  if (!element) return
  element.scrollTop = element.scrollHeight
  followingLatest.value = true
  newPostCount.value = 0
}

async function loadPosts(showSpinner = false, queueIfBusy = false) {
  if (requestInFlight) {
    if (queueIfBusy) queuedRefresh = showSpinner ? 'manual' : 'silent'
    return
  }
  requestInFlight = true
  refreshing.value = showSpinner
  const requestedDate = historyDate.value
  try {
    const result = await listWatchedWeiboPosts(props.author.uid, requestedDate, {}, PAGE_SIZE)
    if (requestedDate !== historyDate.value) return
    const element = scrollRef.value
    const follow = posts.value.length === 0 || !element || nearBottom(element)
    const anchor = element && !follow ? firstVisiblePost(element) : null
    const previousNewest = posts.value.at(-1)?.id
    const latest = (result.items || []).slice().reverse()
    const latestIDs = new Set(latest.map((post) => post.id))
    const retained = posts.value.filter((post) => !latestIDs.has(post.id))
    const updated = retained.length > 0
      ? [...retained, ...latest].sort(comparePosts)
      : latest
    if (retained.length === 0) hasMore.value = result.hasMore ?? false
    if (!follow && previousNewest !== undefined) {
      const previousIndex = updated.findIndex((post) => post.id === previousNewest)
      if (previousIndex >= 0) newPostCount.value += updated.length - previousIndex - 1
    }
    posts.value = updated
    for (const id of reanalysisPendingIds) {
      const post = updated.find((item) => item.id === id)
      if (!post || post.aiSummaryStatus === 'completed' || post.aiSummaryStatus === 'failed') reanalysisPendingIds.delete(id)
    }
    if (reanalysisPendingIds.size === 0 && reanalysisTimer !== undefined) {
      window.clearInterval(reanalysisTimer)
      reanalysisTimer = undefined
    }
    error.value = ''
    loading.value = false
    await nextTick()
    if (follow) scrollToLatest()
    else if (element && anchor?.id) {
      const samePost = Array.from(element.querySelectorAll<HTMLElement>('[data-post-id]'))
        .find((card) => card.dataset.postId === anchor.id)
      if (samePost) element.scrollTop += samePost.getBoundingClientRect().top - element.getBoundingClientRect().top - anchor.offset
    }
  } catch (cause) {
    if (requestedDate === historyDate.value) error.value = cause instanceof Error ? cause.message : '获取微博失败'
  } finally {
    if (requestedDate === historyDate.value) loading.value = false
    requestInFlight = false
    refreshing.value = false
    if (queuedRefresh) {
      const manual = queuedRefresh === 'manual'
      queuedRefresh = null
      void loadPosts(manual)
    }
  }
}

function comparePosts(a: WatchedWeiboPost, b: WatchedWeiboPost) {
  const diff = new Date(a.publishedAt).getTime() - new Date(b.publishedAt).getTime()
  return diff !== 0 ? diff : a.id - b.id
}

async function loadOlderPosts() {
  if (loadingOlder.value || !hasMore.value || posts.value.length === 0) return
  const oldest = posts.value[0]
  const element = scrollRef.value
  const requestedDate = historyDate.value
  const previousHeight = element?.scrollHeight ?? 0
  loadingOlder.value = true
  try {
    const result = await listWatchedWeiboPosts(props.author.uid, requestedDate, {
      beforePublishedAt: oldest.publishedAt,
      beforeId: oldest.id
    }, PAGE_SIZE)
    if (requestedDate !== historyDate.value) return
    const older = (result.items || []).slice().reverse()
    if (older.length > 0) {
      const known = new Set(posts.value.map((post) => post.id))
      posts.value = [...older.filter((post) => !known.has(post.id)), ...posts.value]
    }
    hasMore.value = result.hasMore ?? older.length === PAGE_SIZE
    error.value = ''
    await nextTick()
    if (element) element.scrollTop += element.scrollHeight - previousHeight
  } catch (cause) {
    if (requestedDate === historyDate.value) error.value = cause instanceof Error ? cause.message : '获取更早微博失败'
  } finally {
    loadingOlder.value = false
  }
}

async function openHistory() {
  try {
    const result = await listWatchedWeiboPostDays(props.author.uid)
    historyDays.value = result.days || []
    historyOpen.value = true
  } catch (cause) {
    antMessage.error(cause instanceof Error ? cause.message : '查询微博历史失败')
  }
}

async function selectHistoryDate(date: string) {
  historyOpen.value = false
  historyDate.value = date
  posts.value = []
  hasMore.value = true
  loading.value = true
  await loadPosts(false, true)
}

async function returnToLatest() {
  historyDate.value = ''
  posts.value = []
  hasMore.value = true
  loading.value = true
  await loadPosts(false, true)
}

async function refreshBackfill() {
  try {
    const result = await getWeiboPostBackfill(props.author.uid)
    const previous = backfill.value?.status
    backfill.value = result
    if ((previous === 'pending' || previous === 'running') && result.status === 'complete') void loadPosts()
    updateBackfillTimer()
  } catch { /* The post list remains usable if backfill status cannot load. */ }
}

function updateBackfillTimer() {
  if (disposed) return
  const active = backfill.value?.status === 'pending' || backfill.value?.status === 'running'
  if (active && backfillTimer === undefined) {
    backfillTimer = window.setInterval(() => { void refreshBackfill() }, 60_000)
  } else if (!active && backfillTimer !== undefined) {
    window.clearInterval(backfillTimer)
    backfillTimer = undefined
  }
}

async function startBackfill() {
  if (backfillSubmitting.value) return
  backfillSubmitting.value = true
  try {
    backfill.value = await startWeiboPostBackfill(props.author.uid)
    updateBackfillTimer()
    antMessage.success('已提交微博回溯任务')
  } catch (cause) {
    antMessage.error(cause instanceof Error ? cause.message : '微博回溯提交失败')
  } finally {
    backfillSubmitting.value = false
  }
}

async function pollNow() {
  if (polling.value) return
  polling.value = true
  try {
    let job = await startWeiboPostPoll(props.author.uid)
    for (let attempt = 0; attempt < 60 && !disposed && ['pending', 'running'].includes(job.status); attempt++) {
      await new Promise((resolve) => window.setTimeout(resolve, 2000))
      if (disposed) return
      job = await getWeiboPostPoll(props.author.uid)
    }
    if (disposed) return
    if (job.status === 'failed') throw new Error(job.lastError || '微博轮询失败')
    if (job.status !== 'complete') throw new Error('轮询尚未完成，请稍后查看')
    await loadPosts(true, true)
    antMessage.success(`轮询完成，发现 ${job.newPosts} 条新微博`)
  } catch (cause) {
    antMessage.error(cause instanceof Error ? cause.message : '微博轮询失败')
  } finally {
    polling.value = false
  }
}

async function reanalyzePost(post: WatchedWeiboPost) {
  if (reanalysisSubmitting.value !== null || ['pending', 'processing', 'retry'].includes(post.aiSummaryStatus)) return
  reanalysisSubmitting.value = post.id
  try {
    await reanalyzeWatchedWeiboPost(post.id, props.author.uid)
    post.aiSummaryStatus = 'pending'
    reanalysisPendingIds.add(post.id)
    if (reanalysisTimer === undefined) reanalysisTimer = window.setInterval(() => { void loadPosts() }, 15_000)
    antMessage.success('已加入分析队列，完成后会更新此处')
  } catch (cause) {
    antMessage.error(cause instanceof Error ? cause.message : '重新分析提交失败')
  } finally {
    reanalysisSubmitting.value = null
  }
}

function backfillLabel() {
  if (backfill.value?.status === 'pending') return '等待回溯'
  if (backfill.value?.status === 'running') return '回溯中'
  if (backfill.value?.status === 'exhausted') return '已到最早微博'
  return '微博回溯'
}

function publishedTime(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat('zh-CN', {
    timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit',
    hour: '2-digit', minute: '2-digit', hour12: false
  }).format(date)
}

function summaryStatus(status: WatchedWeiboPost['aiSummaryStatus']) {
  return ({ pending: 'AI 总结排队生成中', processing: '正在生成 AI 总结…',
    retry: 'AI 总结生成遇到问题，稍后重试', failed: 'AI 总结生成失败',
    completed: '暂无 AI 总结', not_requested: '未生成 AI 总结' })[status] || '暂无 AI 总结'
}

function mediaURL(value: string) {
  try {
    const url = new URL(value)
    if (url.hostname === 'sinaimg.cn' || url.hostname.endsWith('.sinaimg.cn')) {
      url.protocol = 'https:'
      return avatarDisplayURL(url.toString())
    }
  } catch {
    // Keep the original value for non-URL or unexpected input.
  }
  return value
}

function iconStyle(icon: string) {
  const url = mediaURL(icon)
  return { WebkitMaskImage: `url(${url})`, maskImage: `url(${url})` }
}

function isImageLink(segment: WeiboContentSegment) {
  if (segment.type !== 'link') return false
  if (segment.text === '查看图片') return true
  try {
    return /\.(jpe?g|png|gif|webp|avif)$/i.test(new URL(segment.href).pathname)
  } catch {
    return false
  }
}

function openContentLink(event: MouseEvent, segment: WeiboContentSegment) {
  if (segment.type !== 'link' || !isImageLink(segment)) return
  event.preventDefault()
  previewURL.value = mediaURL(segment.href)
}

onMounted(() => {
  disposed = false
  void loadPosts()
  void refreshBackfill()
  postsTimer = window.setInterval(() => { void loadPosts() }, 20 * 60_000)
})
onUnmounted(() => {
  disposed = true
  if (postsTimer !== undefined) window.clearInterval(postsTimer)
  if (backfillTimer !== undefined) window.clearInterval(backfillTimer)
  if (reanalysisTimer !== undefined) window.clearInterval(reanalysisTimer)
})
</script>

<template>
  <section class="watched-posts-pane" :class="{ 'mobile-header-collapsed': !headerExpanded }" aria-label="关注的人发布的微博">
    <header class="chat-head watched-posts-head">
      <div class="watched-posts-title">
        <a-button class="mobile-menu-button" aria-label="打开侧栏" @click="emit('openSidebar')"><MenuOutlined /></a-button>
        <a class="chat-group-link" :href="`https://weibo.com/u/${author.uid}`" target="_blank" rel="noopener noreferrer"><span>{{ author.name }}</span><ExportOutlined aria-hidden="true" /></a>
        <a-button class="mobile-header-toggle" :aria-label="headerExpanded ? '收起顶部工具栏' : '展开顶部工具栏'" :aria-expanded="headerExpanded" @click="headerExpanded = !headerExpanded">
          <UpOutlined v-if="headerExpanded" /><DownOutlined v-else />
        </a-button>
      </div>
      <div class="head-actions">
        <a-button aria-label="查看微博历史" @click="openHistory"><CalendarOutlined />查看历史</a-button>
        <a-tooltip :title="backfill?.status === 'exhausted' ? '微博接口当前未返回更早记录；不代表这是该账号的第一条微博。' : undefined" :overlay-style="{ maxWidth: 'min(440px, calc(100vw - 24px))' }">
          <span class="watched-backfill-trigger">
            <a-button :loading="backfillSubmitting || backfill?.status === 'running'" :disabled="backfill?.status === 'pending' || backfill?.status === 'running' || backfill?.status === 'exhausted'" aria-label="微博回溯" @click="startBackfill"><HistoryOutlined />{{ backfillLabel() }}</a-button>
          </span>
        </a-tooltip>
        <a-button :loading="polling" aria-label="立即轮询微博" @click="pollNow"><ReloadOutlined />立即轮询</a-button>
      </div>
    </header>
    <div v-if="historyDate || backfill?.status === 'failed' || backfill?.status === 'running'" class="watched-posts-banner">
      <span v-if="historyDate">{{ historyDate }} 的微博 <button type="button" @click="returnToLatest">返回最新</button></span>
      <span v-if="backfill?.status === 'running'">正在回溯第 {{ backfill.nextPage }} 页及更早微博…</span>
      <span v-if="backfill?.status === 'failed'" role="alert">微博回溯失败：{{ backfill.lastError || '请重试' }}</span>
    </div>
    <div ref="scrollRef" class="watched-posts-scroll" @scroll.passive="updateScrollPosition">
      <div v-if="loading" class="watched-posts-status">正在加载微博…</div>
      <div v-else-if="error && posts.length === 0" class="watched-posts-status watched-posts-error" role="alert">{{ error }}</div>
      <div v-else-if="posts.length === 0" class="watched-posts-status">还没有采集到关注人的微博。</div>
      <div v-else class="watched-posts-list">
        <p v-if="error" class="watched-posts-error" role="alert">更新失败：{{ error }}</p>
        <article v-for="post in posts" :key="post.id" class="watched-post" :data-post-id="post.id">
          <div class="watched-post-author">
            <img v-if="post.avatarUrl" class="watched-post-avatar" :src="avatarDisplayURL(post.avatarUrl)" alt="" referrerpolicy="no-referrer" />
            <span v-else class="watched-post-avatar watched-post-avatar-fallback" :style="{ backgroundColor: avatarColor(post.authorUid) }">{{ initials(post.authorName) }}</span>
            <div class="watched-post-author-copy">
              <strong>{{ post.authorName || post.authorUid }}</strong>
              <div class="watched-post-meta">
                <span>发博 <time :datetime="post.publishedAt">{{ publishedTime(post.publishedAt) }}</time></span>
                <span aria-hidden="true">·</span>
                <span>企微 <time v-if="post.notificationSentAt" :datetime="post.notificationSentAt">{{ publishedTime(post.notificationSentAt) }}</time><span v-else>未发送</span></span>
              </div>
            </div>
            <div class="watched-post-actions">
              <button class="watched-post-reanalyze" type="button" :disabled="reanalysisSubmitting === post.id || ['pending', 'processing', 'retry'].includes(post.aiSummaryStatus)" :aria-busy="reanalysisSubmitting === post.id || post.aiSummaryStatus === 'processing'" @click="reanalyzePost(post)">{{ reanalysisSubmitting === post.id ? '提交中…' : post.aiSummaryStatus === 'processing' ? '分析中…' : ['pending', 'retry'].includes(post.aiSummaryStatus) ? '等待分析' : '重新 AI 分析' }}</button>
              <a class="watched-post-link" :href="post.url" target="_blank" rel="noopener noreferrer" aria-label="打开微博原帖">查看原帖</a>
            </div>
          </div>
          <div class="watched-post-columns">
            <section class="watched-post-card watched-post-original">
              <h3>微博原文</h3>
              <p class="watched-post-text">
                <template v-for="(segment, index) in weiboContentSegments(post.contentHtml, post.content || '（这条微博没有文字正文）', post.urls)" :key="index">
                  <a v-if="segment.type === 'mention'" class="watched-post-mention" :href="segment.href" target="_blank" rel="noopener noreferrer">{{ segment.text }}</a>
                  <a v-else-if="segment.type === 'link'" class="watched-post-url" :href="mediaURL(segment.href)" target="_blank" rel="noopener noreferrer" @click="openContentLink($event, segment)"><span v-if="segment.icon" class="watched-post-url-icon" :style="iconStyle(segment.icon)" aria-hidden="true"></span>{{ segment.text }}</a>
                  <template v-else>{{ segment.text }}</template>
                </template>
              </p>
              <div v-if="post.isRepost" class="watched-post-repost">
                <strong>转发自 <a v-if="post.repostedAuthorName" class="watched-post-mention" :href="`https://weibo.com/n/${post.repostedAuthorName}`" target="_blank" rel="noopener noreferrer">@{{ post.repostedAuthorName }}</a><span v-else>@原作者</span></strong>
                <p class="watched-post-text">
                  <template v-for="(segment, index) in weiboContentSegments(post.repostedContentHtml, post.repostedContent || '（被转发内容没有文字正文）', post.repostedUrls)" :key="index">
                    <a v-if="segment.type === 'mention'" class="watched-post-mention" :href="segment.href" target="_blank" rel="noopener noreferrer">{{ segment.text }}</a>
                    <a v-else-if="segment.type === 'link'" class="watched-post-url" :href="mediaURL(segment.href)" target="_blank" rel="noopener noreferrer" @click="openContentLink($event, segment)"><span v-if="segment.icon" class="watched-post-url-icon" :style="iconStyle(segment.icon)" aria-hidden="true"></span>{{ segment.text }}</a>
                    <template v-else>{{ segment.text }}</template>
                  </template>
                </p>
              </div>
            </section>
            <section class="watched-post-card watched-post-summary">
              <h3>AI 总结</h3>
              <p v-if="post.aiSummary && ['pending', 'processing', 'retry'].includes(post.aiSummaryStatus)" class="watched-post-summary-update">旧分析仍显示，新分析正在生成…</p>
              <div v-if="post.aiSummary" class="watched-post-summary-sections">
                <section v-for="(section, index) in summarySections(post.aiSummary)" :key="`${post.id}-${index}`" class="watched-post-summary-section">
                  <h4>{{ section.title }}</h4>
                  <ul v-if="section.title === '相关行业' && section.body.trim() !== '无' && section.body.trim() !== '没有明确相关行业。'" class="watched-post-summary-list">
                    <li v-for="(industry, industryIndex) in industryItems(section.body)" :key="industryIndex"><strong v-if="industry.name">{{ industry.name }}</strong><span v-if="industry.detail">{{ industry.detail }}</span></li>
                  </ul>
                  <ul v-else-if="section.title === '股票候选' && section.body.trim() !== '无'" class="watched-post-summary-list">
                    <li v-for="(candidate, candidateIndex) in candidateItems(section.body)" :key="candidateIndex"><strong v-if="candidate.name">{{ candidate.name }}</strong><span v-if="candidate.detail">{{ candidate.detail }}</span></li>
                  </ul>
                  <p v-else class="watched-post-text">{{ section.body }}</p>
                </section>
              </div>
              <p v-else class="watched-post-summary-empty">{{ summaryStatus(post.aiSummaryStatus) }}</p>
            </section>
          </div>
        </article>
      </div>
    </div>
    <ScrollToLatestButton v-if="!followingLatest && posts.length" :label="newPostCount ? `${newPostCount} 条新微博 · 回到底部` : '回到底部'" @click="scrollToLatest" />
    <HistoryCalendarDialog v-if="historyOpen" :days="historyDays" title="选择微博日期" item-label="微博" @close="historyOpen = false" @select="selectHistoryDate" />
    <Teleport to="body">
      <div v-if="previewURL" class="image-preview" role="dialog" aria-modal="true" aria-label="图片预览" @click="previewURL = ''">
        <button type="button" aria-label="关闭图片预览" @click="previewURL = ''">×</button>
        <img :src="previewURL" alt="微博图片预览" referrerpolicy="no-referrer" @click.stop />
      </div>
    </Teleport>
  </section>
</template>
