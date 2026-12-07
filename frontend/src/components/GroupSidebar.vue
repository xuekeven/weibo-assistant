<script setup lang="ts">
import { DownOutlined, ReloadOutlined, SearchOutlined } from '@ant-design/icons-vue'
import { avatarDisplayURL, type Group, type MonitorStatus, type WatchedWeiboAuthor } from '../api'
import { avatarColor, formatTime, initials } from '../utils/presentation'

defineProps<{
  visibleGroups: Group[]
  watchedAuthors: WatchedWeiboAuthor[]
  selectedGroupId: number | null
  selectedAuthorUid: string
  loading: boolean
  monitor: MonitorStatus | null
  monitorTone: string
  monitorLabel: string
  monitorHeartbeatLabel: string
  realtimeStatus: string
  unreadByGroup: Record<number, number>
  themeOptions: { value: string; label: string }[]
}>()

const groupQuery = defineModel<string>('groupQuery', { required: true })
const monitorExpanded = defineModel<boolean>('monitorExpanded', { required: true })
const themePreference = defineModel<string>('themePreference', { required: true })

defineEmits<{
  refresh: []
  select: [group: Group]
  selectAuthor: [author: WatchedWeiboAuthor]
  resize: [event: PointerEvent]
}>()
</script>

<template>
  <aside class="group-pane" aria-label="群聊与关注人列表">
    <div class="pane-head">
      <div>
        <h1>微博助手</h1>
      </div>
      <div class="pane-actions">
        <a-select v-model:value="themePreference" class="theme-select" aria-label="外观主题"
          :options="themeOptions" popup-class-name="filter-select-dropdown" />
        <a-button size="small" aria-label="刷新全部数据" :aria-busy="loading" :disabled="loading" @click="$emit('refresh')"><ReloadOutlined :spin="loading" /></a-button>
      </div>
    </div>

    <button class="monitor-strip" :class="monitorTone" type="button" :aria-expanded="monitorExpanded" @click="monitorExpanded = !monitorExpanded">
      <span class="monitor-copy">
        <span class="monitor-title-row">
          <span class="status-dot"></span>
          <strong>{{ monitorLabel }}</strong>
          <DownOutlined class="monitor-chevron" :class="{ expanded: monitorExpanded }" />
        </span>
        <span v-if="monitorExpanded" class="monitor-details">
          <span><b>Chrome / CDP</b><em>{{ monitorLabel }}</em></span>
          <span><b>前端实时连接</b><em>{{ realtimeStatus === 'connected' ? '已连接' : '正在恢复' }}</em></span>
          <span><b>最近心跳</b><em>{{ monitorHeartbeatLabel.replace('最后监控：', '') }}</em></span>
          <span><b>最近消息</b><em>{{ formatTime(monitor?.lastMessageAt) }}</em></span>
          <span v-if="monitor?.lastError" class="detail-error"><b>最近错误</b><em>{{ monitor.lastError }}</em></span>
        </span>
      </span>
    </button>

    <div class="group-search">
      <a-input v-model:value="groupQuery" size="large" placeholder="搜索群聊或关注的人" aria-label="搜索群聊或关注的人" class="group-search-input"><template #prefix><SearchOutlined /></template></a-input>
    </div>

    <div class="group-list">
      <div v-if="loading && visibleGroups.length === 0" class="group-skeletons" aria-label="正在加载群聊">
        <a-skeleton v-for="index in 3" :key="index" active :title="false" :paragraph="{ rows: 2 }" class="group-skeleton" />
      </div>
      <button v-for="group in visibleGroups" :key="group.id" class="group-row" :class="{ active: String(group.id) === String(selectedGroupId) }" type="button" @click="$emit('select', group)">
        <img v-if="group.avatarUrl" class="avatar" :src="avatarDisplayURL(group.avatarUrl)" alt="" referrerpolicy="no-referrer" />
        <span v-else class="avatar" :style="{ backgroundColor: avatarColor(group.weiboGroupId || group.name) }">{{ initials(group.name) }}</span>
        <span class="group-copy"><strong>{{ group.name }}</strong><span>{{ group.lastMessagePreview || '等待新消息' }}</span></span>
        <time>{{ formatTime(group.lastMessageAt || group.updatedAt, { seconds: false }) }}</time>
        <a-badge
          v-if="unreadByGroup[group.id]"
          class="unread-badge"
          :count="Math.min(unreadByGroup[group.id], 99)"
          :title="`${unreadByGroup[group.id]} 条未读消息`"
        />
      </button>
      <button v-for="author in watchedAuthors" :key="`author-${author.uid}`" class="group-row" :class="{ active: author.uid === selectedAuthorUid }" type="button" @click="$emit('selectAuthor', author)">
        <img v-if="author.avatarUrl" class="avatar" :src="avatarDisplayURL(author.avatarUrl)" alt="" referrerpolicy="no-referrer" />
        <span v-else class="avatar" :style="{ backgroundColor: avatarColor(author.uid) }">{{ initials(author.name) }}</span>
        <span class="group-copy"><strong>{{ author.name }}</strong><span>{{ author.postCount }} 条微博 · 原创与转发</span></span>
        <time>{{ formatTime(author.lastPostAt, { seconds: false }) }}</time>
      </button>
      <div v-if="!loading && visibleGroups.length === 0 && watchedAuthors.length === 0" class="sidebar-empty">
        <strong>{{ groupQuery ? '没有匹配的结果' : '还没有内容' }}</strong>
        <span>{{ groupQuery ? '尝试更换关键词。' : '采集到消息或微博后会显示在这里。' }}</span>
        <button v-if="groupQuery" type="button" @click="groupQuery = ''">清空搜索</button>
        <button v-else type="button" @click="$emit('refresh')">重新加载</button>
      </div>
    </div>
    <button class="sidebar-resizer" type="button" aria-label="拖动调整群聊栏宽度" @pointerdown="$emit('resize', $event)"></button>
  </aside>
</template>
