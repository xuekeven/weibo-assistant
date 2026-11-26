import { computed, onMounted, onUnmounted, ref, watch } from 'vue'

type Theme = 'system' | 'light' | 'dark'
const storageKey = 'weibo-assistant-theme'

function readTheme(): Theme {
  try {
    const value = localStorage.getItem(storageKey)
    return value === 'light' || value === 'dark' ? value : 'system'
  } catch {
    return 'system'
  }
}

export function useTheme() {
  const themePreference = ref<Theme>(readTheme())
  const media = window.matchMedia('(prefers-color-scheme: dark)')
  const systemDark = ref(media.matches)
  const isDark = computed(() => themePreference.value === 'dark' ||
    (themePreference.value === 'system' && systemDark.value))

  watch(isDark, (dark) => {
    document.documentElement.dataset.theme = dark ? 'dark' : 'light'
  }, { immediate: true, flush: 'sync' })

  watch(themePreference, (value) => {
    try { localStorage.setItem(storageKey, value) } catch { /* Apply even when storage is unavailable. */ }
  })

  const updateSystem = (event: MediaQueryListEvent) => { systemDark.value = event.matches }
  const syncStorage = (event: StorageEvent) => {
    if (event.key === storageKey || event.key === null) themePreference.value = readTheme()
  }
  onMounted(() => {
    media.addEventListener('change', updateSystem)
    window.addEventListener('storage', syncStorage)
  })
  onUnmounted(() => {
    media.removeEventListener('change', updateSystem)
    window.removeEventListener('storage', syncStorage)
  })

  return { themePreference, isDark }
}
