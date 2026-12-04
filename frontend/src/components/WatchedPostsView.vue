<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import { CalendarOutlined, ExportOutlined, HistoryOutlined, MenuOutlined, ReloadOutlined } from '@ant-design/icons-vue'
import { message as antMessage } from 'ant-design-vue'
import HistoryCalendarDialog from './HistoryCalendarDialog.vue'
import { avatarDisplayURL, getWeiboPostBackfill, listWatchedWeiboPostDays, listWatchedWeiboPosts, startWeiboPostBackfill, type WatchedWeiboAuthor, type WatchedWeiboPost, type WeiboPostBackfill } from '../api'
import { avatarColor, initials } from '../utils/presentation'

const emit = defineEmits<{ openSidebar: [] }>()
const props = defineProps<{ author: WatchedWeiboAuthor }>()
const posts = ref<WatchedWeiboPost[]>([])
const loading = ref(true)
const refreshing = ref(false)
const error = ref('')
const scrollRef = ref<HTMLElement | null>(null)
const followingLatest = ref(true)
const newPostCount = ref(0)
const historyDate = ref('')
const historyDays = ref<string[]>([])
const historyOpen = ref(false)
const backfill = ref<WeiboPostBackfill | null>(null)
const backfillSubmitting = ref(false)
let postsTimer: number | undefined
let backfillTimer: number | undefined
let disposed = false
let requestInFlight = false
let queuedRefresh: 'manual' | 'silent' | null = null

type SummarySection = { title: string; body: string }

function summarySections(summary: string): SummarySection[] {
  const sections: SummarySection[] = []
  let current: SummarySection | null = null
  for (const line of summary.split('\n')) {
    const match = line.match(/^(原文大意|相关行业|股票候选|可考虑买入的候选（需核验）|风险与待核验)[：:]\s*(.*)$/)
    if (match) {
      if (current && current.title !== '原文大意') sections.push(current)
      const title = match[1] === '可考虑买入的候选（需核验）' ? '股票候选' : match[1]!
      current = { title, body: match[2] || '' }
    } else if (current) {
      current.body += `${current.body ? '\n' : ''}${line}`
    }
  }
  if (current && current.title !== '原文大意') sections.push(current)
  return sections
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
    const result = await listWatchedWeiboPosts(props.author.uid, requestedDate)
    if (requestedDate !== historyDate.value) return
    const element = scrollRef.value
    const follow = posts.value.length === 0 || !element || nearBottom(element)
    const anchor = element && !follow ? firstVisiblePost(element) : null
    const previousNewest = posts.value.at(-1)?.id
    const updated = (result.items || []).slice().reverse()
    if (!follow && previousNewest !== undefined) {
      const previousIndex = updated.findIndex((post) => post.id === previousNewest)
      if (previousIndex >= 0) newPostCount.value += updated.length - previousIndex - 1
    }
    posts.value = updated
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
  loading.value = true
  await loadPosts(false, true)
}

async function returnToLatest() {
  historyDate.value = ''
  posts.value = []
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
})
</script>

<template>
  <section class="watched-posts-pane" aria-label="关注的人发布的微博">
    <header class="chat-head watched-posts-head">
      <div class="watched-posts-title">
        <a-button class="mobile-menu-button" aria-label="打开侧栏" @click="emit('openSidebar')"><MenuOutlined /></a-button>
        <a class="chat-group-link" :href="`https://weibo.com/u/${author.uid}`" target="_blank" rel="noopener noreferrer"><span>{{ author.name }}</span><ExportOutlined aria-hidden="true" /></a>
      </div>
      <div class="head-actions">
        <a-button aria-label="查看微博历史" @click="openHistory"><CalendarOutlined />查看历史</a-button>
        <a-button :loading="backfillSubmitting || backfill?.status === 'running'" :disabled="backfill?.status === 'pending' || backfill?.status === 'running' || backfill?.status === 'exhausted'" aria-label="微博回溯" @click="startBackfill"><HistoryOutlined />{{ backfillLabel() }}</a-button>
        <a-button :loading="refreshing" aria-label="刷新微博" @click="loadPosts(true, true)"><ReloadOutlined />刷新</a-button>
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
              <time :datetime="post.publishedAt">{{ publishedTime(post.publishedAt) }}</time>
            </div>
            <span class="watched-post-kind">{{ post.isRepost ? '转发' : '原创' }}</span>
            <a class="watched-post-link" :href="post.url" target="_blank" rel="noopener noreferrer" aria-label="打开微博原帖"><ExportOutlined />查看原帖</a>
          </div>
          <div class="watched-post-columns">
            <section class="watched-post-card watched-post-original">
              <h3>微博原文</h3>
              <p class="watched-post-text">{{ post.content || '（这条微博没有文字正文）' }}</p>
              <div v-if="post.isRepost" class="watched-post-repost">
                <strong>转发自 @{{ post.repostedAuthorName || '原作者' }}</strong>
                <p class="watched-post-text">{{ post.repostedContent || '（被转发内容没有文字正文）' }}</p>
              </div>
            </section>
            <section class="watched-post-card watched-post-summary">
              <h3>AI 总结</h3>
              <div v-if="post.aiSummary" class="watched-post-summary-sections">
                <section v-for="(section, index) in summarySections(post.aiSummary)" :key="`${post.id}-${index}`" class="watched-post-summary-section">
                  <h4>{{ section.title }}</h4>
                  <p class="watched-post-text">{{ section.body }}</p>
                </section>
              </div>
              <p v-else class="watched-post-summary-empty">{{ summaryStatus(post.aiSummaryStatus) }}</p>
            </section>
          </div>
        </article>
      </div>
    </div>
    <button v-if="!followingLatest && posts.length" class="watched-posts-latest" type="button" @click="scrollToLatest">
      {{ newPostCount ? `${newPostCount} 条新微博 · 回到最新` : '回到最新微博' }}
    </button>
    <HistoryCalendarDialog v-if="historyOpen" :days="historyDays" title="选择微博日期" item-label="微博" @close="historyOpen = false" @select="selectHistoryDate" />
  </section>
</template>
