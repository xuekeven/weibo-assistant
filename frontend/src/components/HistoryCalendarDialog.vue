<script setup lang="ts">
import { computed, ref } from 'vue'
import { CloseOutlined, LeftOutlined, RightOutlined } from '@ant-design/icons-vue'

const props = defineProps<{ days: string[]; title?: string; itemLabel?: string }>()
const emit = defineEmits<{ close: []; select: [date: string] }>()

const today = new Date()
const year = ref(today.getFullYear())
const month = ref(today.getMonth() + 1)
const selectedDate = ref('')
const weekdays = ['一', '二', '三', '四', '五', '六', '日']
const availableDates = computed(() => new Set(props.days))
const monthIndex = computed(() => year.value * 12 + month.value - 1)
const availableMonths = computed(() => props.days.map((date) => date.slice(0, 7)).sort())
const firstMonthIndex = computed(() => {
  const first = availableMonths.value[0]
  return first ? Number(first.slice(0, 4)) * 12 + Number(first.slice(5, 7)) - 1 : today.getFullYear() * 12 + today.getMonth()
})
const lastMonthIndex = computed(() => {
  const last = availableMonths.value.at(-1)
  const lastAvailable = last ? Number(last.slice(0, 4)) * 12 + Number(last.slice(5, 7)) - 1 : 0
  return Math.max(today.getFullYear() * 12 + today.getMonth(), lastAvailable)
})
const canGoPrevious = computed(() => monthIndex.value > firstMonthIndex.value)
const canGoNext = computed(() => monthIndex.value < lastMonthIndex.value)
const cells = computed(() => {
  const leading = (new Date(year.value, month.value - 1, 1).getDay() + 6) % 7
  const total = new Date(year.value, month.value, 0).getDate()
  const result: Array<{ day: number; date: string; available: boolean } | null> = Array.from({ length: leading }, () => null)
  for (let day = 1; day <= total; day++) {
    const date = `${year.value}-${String(month.value).padStart(2, '0')}-${String(day).padStart(2, '0')}`
    result.push({ day, date, available: availableDates.value.has(date) })
  }
  return result
})

function moveMonth(offset: -1 | 1) {
  const next = monthIndex.value + offset
  if (next < firstMonthIndex.value || next > lastMonthIndex.value) return
  year.value = Math.floor(next / 12)
  month.value = next % 12 + 1
  selectedDate.value = ''
}
</script>

<template>
  <div class="history-calendar-backdrop" @click.self="emit('close')" @keydown.esc="emit('close')">
    <section class="history-calendar-dialog" role="dialog" aria-modal="true" aria-labelledby="history-calendar-title">
      <header class="history-calendar-header">
        <h3 id="history-calendar-title">{{ title || '选择消息日期' }}</h3>
        <a-button type="text" class="history-calendar-close" aria-label="关闭" @click="emit('close')"><CloseOutlined /></a-button>
      </header>
      <div class="history-calendar-navigation">
        <button type="button" class="history-calendar-nav-button" aria-label="上个月" title="上个月" :disabled="!canGoPrevious" @click="moveMonth(-1)"><LeftOutlined /></button>
        <strong class="history-calendar-month" aria-live="polite">{{ year }} 年 {{ month }} 月</strong>
        <button type="button" class="history-calendar-nav-button" aria-label="下个月" title="下个月" :disabled="!canGoNext" @click="moveMonth(1)"><RightOutlined /></button>
      </div>
      <div class="history-calendar-grid" :aria-label="`有${itemLabel || '聊天记录'}的日期可选择`">
        <span v-for="weekday in weekdays" :key="weekday" class="history-calendar-weekday">{{ weekday }}</span>
        <template v-for="(cell, index) in cells" :key="index">
          <span v-if="!cell" aria-hidden="true"></span>
          <button
            v-else
            type="button"
            class="history-calendar-day"
            :class="{ selected: selectedDate === cell.date }"
            :disabled="!cell.available"
            :aria-label="`${cell.date}${cell.available ? `，有${itemLabel || '聊天记录'}` : `，没有${itemLabel || '聊天记录'}`}`"
            @click="selectedDate = cell.date"
          >{{ cell.day }}</button>
        </template>
      </div>
      <div class="history-calendar-actions">
        <button type="button" class="history-calendar-cancel" @click="emit('close')">取消</button>
        <button type="button" class="history-calendar-confirm" :disabled="!selectedDate" @click="emit('select', selectedDate)">确定</button>
      </div>
    </section>
  </div>
</template>
