<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { CloseOutlined } from '@ant-design/icons-vue'
import { message as antMessage } from 'ant-design-vue'
import { dailyDigestImageURL, getDailyDigest, listDailyDigests, sendDailyDigest, type DailyDigestView } from '../api'

const emit = defineEmits<{ close: []; preview: [url: string] }>()
const dates = ref<string[]>([])
const selectedDate = ref('')
const loading = ref(true)
const error = ref('')
const imageFailed = ref(false)
const view = ref<DailyDigestView | null>(null)
const viewLoading = ref(false)
const viewError = ref('')
const sending = ref(false)
const imageVersion = Date.now()
const weekdays = ['一', '二', '三', '四', '五', '六', '日']
const availableDates = computed(() => new Set(dates.value))
const templateDate = computed(() => selectedDate.value >= '2026-12-01')
const leftSections = computed(() => view.value?.sections.filter((_, index) => index % 2 === 0) || [])
const rightSections = computed(() => view.value?.sections.filter((_, index) => index % 2 === 1) || [])
const monthCount = ref(6)
const calendarRef = ref<HTMLElement | null>(null)
let loadingOlderMonths = false
const beijingDateParts = new Intl.DateTimeFormat('en-US', {
  timeZone: 'Asia/Shanghai', year: 'numeric', month: 'numeric'
}).formatToParts(new Date())
const anchorYear = Number(beijingDateParts.find((part) => part.type === 'year')?.value)
const anchorMonth = Number(beijingDateParts.find((part) => part.type === 'month')?.value)
const months = computed(() => Array.from({ length: monthCount.value }, (_, index) => {
  const offset = monthCount.value - index - 1
  const first = new Date(Date.UTC(anchorYear, anchorMonth - offset - 1, 1))
  const year = first.getUTCFullYear()
  const month = first.getUTCMonth() + 1
  const leading = (first.getUTCDay() + 6) % 7
  const total = new Date(Date.UTC(year, month, 0)).getUTCDate()
  const cells: Array<{ day: number; date: string } | null> = Array.from({ length: leading }, () => null)
  for (let day = 1; day <= total; day++) {
    cells.push({ day, date: `${year}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}` })
  }
  return { key: `${year}-${month}`, label: `${year} 年 ${month} 月`, cells }
}))

onMounted(async () => {
  try {
    const result = await listDailyDigests()
    dates.value = result.dates || []
    if (dates.value[0]) chooseDate(dates.value[0])
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '获取日报失败'
  } finally {
    loading.value = false
    await nextTick()
    if (calendarRef.value) calendarRef.value.scrollTop = calendarRef.value.scrollHeight
  }
})

function chooseDate(date: string) {
  if (!availableDates.value.has(date)) return
  selectedDate.value = date
  imageFailed.value = false
  view.value = null
  viewError.value = ''
  if (date >= '2026-12-01') void loadView(date)
}

async function loadView(date: string) {
  viewLoading.value = true
  try {
    const result = await getDailyDigest(date)
    if (selectedDate.value === date) view.value = result
  } catch (cause) {
    if (selectedDate.value === date) viewError.value = cause instanceof Error ? cause.message : '获取日报失败'
  } finally {
    if (selectedDate.value === date) viewLoading.value = false
  }
}

function categoryIcon(category: string) {
  return ({ 金融投资: '¥', 健康养生: '+', 社会热点: '◎', 学习提升: '✦', 科技应用: '◇', 消费生活: '⌂' } as Record<string, string>)[category] || '○'
}

async function sendSelectedDigest() {
  if (!selectedDate.value || sending.value) return
  const date = selectedDate.value
  sending.value = true
  try {
    await sendDailyDigest(date)
    antMessage.success(`${date} 日报已发送到企微`)
  } catch (cause) {
    antMessage.error(cause instanceof Error ? cause.message : '企微发送失败')
  } finally {
    sending.value = false
  }
}

async function loadOlderMonths(event: Event) {
  const calendar = event.target as HTMLElement
  if (loadingOlderMonths || calendar.scrollTop > 280) return
  loadingOlderMonths = true
  const previousHeight = calendar.scrollHeight
  const previousTop = calendar.scrollTop
  monthCount.value += 6
  await nextTick()
  calendar.scrollTop = previousTop + calendar.scrollHeight - previousHeight
  loadingOlderMonths = false
}
</script>

<template>
  <div class="daily-digest-backdrop" @click.self="emit('close')" @keydown.esc="emit('close')">
    <section class="daily-digest-dialog" role="dialog" aria-modal="true" aria-labelledby="daily-digest-title">
      <header class="daily-digest-header">
        <div>
          <h3 id="daily-digest-title">每日总结</h3>
          <p>选择日期查看群聊日报</p>
        </div>
        <a-button type="text" class="daily-digest-close" aria-label="关闭" @click="emit('close')"><CloseOutlined /></a-button>
      </header>
      <div v-if="loading" class="daily-digest-empty">正在加载日报…</div>
      <div v-else-if="error" class="daily-digest-empty daily-digest-error" role="alert">{{ error }}</div>
      <div v-else class="daily-digest-content">
        <nav ref="calendarRef" class="daily-digest-calendar" aria-label="日报日期" @scroll="loadOlderMonths">
          <section v-for="month in months" :key="month.key" class="daily-digest-month" :aria-label="month.label">
            <h4>{{ month.label }}</h4>
            <div class="daily-digest-month-grid">
              <span v-for="weekday in weekdays" :key="weekday" class="daily-digest-weekday">{{ weekday }}</span>
              <template v-for="(cell, index) in month.cells" :key="index">
                <span v-if="!cell" aria-hidden="true"></span>
                <button
                  v-else
                  type="button"
                  class="daily-digest-day"
                  :class="{ selected: selectedDate === cell.date, unavailable: !availableDates.has(cell.date) }"
                  :aria-label="`${cell.date}${availableDates.has(cell.date) ? '，有总结' : '，此天没有总结'}`"
                  :aria-current="selectedDate === cell.date ? 'date' : undefined"
                  :aria-disabled="!availableDates.has(cell.date)"
                  :tabindex="availableDates.has(cell.date) ? 0 : -1"
                  :title="availableDates.has(cell.date) ? `${cell.date} 群聊日报` : '此天没有总结'"
                  @click="chooseDate(cell.date)"
                >{{ cell.day }}</button>
              </template>
            </div>
          </section>
        </nav>
        <div class="daily-digest-viewer">
          <div v-if="!selectedDate" class="daily-digest-empty">暂无群聊日报</div>
          <template v-else>
            <div class="daily-digest-viewer-toolbar">
              <div class="daily-digest-viewer-title">{{ selectedDate }} 群聊日报</div>
              <a-button type="primary" :loading="sending" :disabled="sending" @click="sendSelectedDigest">{{ templateDate ? '企微发送文字' : '企微发送图片' }}</a-button>
            </div>
            <template v-if="templateDate">
              <div v-if="viewLoading" class="daily-digest-empty">正在加载日报…</div>
              <div v-else-if="viewError" class="daily-digest-empty daily-digest-error" role="alert">{{ viewError }}</div>
              <div v-else-if="view" class="daily-digest-template-scroll">
                <article class="daily-digest-template" :aria-label="`${view.date} 群聊日报`">
                  <header class="daily-digest-template-header">
                    <h4>群聊日报 · {{ view.date }}</h4>
                    <p>{{ view.group }} · {{ view.messageCount }} 条消息精选 · 消息时间从 {{ view.sourceDate }} 00:00 至 {{ view.date }} 00:00前（北京时间）</p>
                  </header>
                  <div v-if="view.sections.length" class="daily-digest-template-columns">
                    <div v-for="(column, side) in [leftSections, rightSections]" :key="side" class="daily-digest-template-column">
                      <section v-for="(section, index) in column" :key="section.category" class="daily-digest-template-card" :class="`daily-digest-tone-${(index * 2 + side) % 6}`">
                        <h5><span aria-hidden="true">{{ categoryIcon(section.category) }}</span>{{ section.category }}</h5>
                        <ul><li v-for="(item, itemIndex) in section.items" :key="itemIndex">{{ item }}</li></ul>
                      </section>
                    </div>
                  </div>
                  <p v-else class="daily-digest-template-empty">昨日没有值得归纳的话题</p>
                  <footer>依据群聊消息整理 · 投资和健康内容请自行核实</footer>
                </article>
              </div>
            </template>
            <template v-else>
              <div v-if="imageFailed" class="daily-digest-empty daily-digest-error" role="alert">图片加载失败，请重新选择日期。</div>
              <button v-else type="button" class="daily-digest-image-button" aria-label="查看大图" @click="emit('preview', dailyDigestImageURL(selectedDate, imageVersion))">
                <img :key="selectedDate" :src="dailyDigestImageURL(selectedDate, imageVersion)" :alt="`${selectedDate} 群聊日报`" @error="imageFailed = true" />
              </button>
              <span v-if="!imageFailed" class="daily-digest-hint">点击图片查看大图</span>
            </template>
          </template>
        </div>
      </div>
    </section>
  </div>
</template>
