export type WeiboContentSegment =
  | { type: 'text'; text: string }
  | { type: 'mention'; text: string; href: string }
  | { type: 'link'; text: string; href: string; icon?: string }

export type WeiboContentURL = {
  shortUrl?: string
  longUrl?: string
  title?: string
  icon?: string
}

const tokenPattern = /<a\b([^>]*)>([\s\S]*?)<\/a>|<br\s*\/?>|<img\b([^>]*)>/gi
const tagPattern = /<[^>]+>/g
const iconClassPattern = /\bclass\s*=\s*["']?icon-link\b/i
const expandPattern = /<(?:span|a)\b[^>]*class\s*=\s*["']?[^"'>]*\bexpand\b[^>]*>[\s\S]*?<\/(?:span|a)>/i
const plainPattern = /(https?:\/\/[^\s<>"'，。；、！？）】》]+)|(@[\p{L}\p{N}_-]+)/gu
const trailingURLPunctuation = /[.,;:!?)]+$/

/**
 * Convert Weibo's rich `text` HTML into segments so mentions, topics and link
 * cards render like the native Weibo client, while keeping plain text intact.
 * When the HTML is only a truncated preview (long post with an expand marker),
 * the full plain text is used instead so no expand control is needed.
 */
export function weiboContentSegments(html?: string, fallbackText = '', urls: WeiboContentURL[] = []): WeiboContentSegment[] {
  let source = (html || '').trim()
  if (!source) return plainSegments(fallbackText, urls)
  if (expandPattern.test(source)) {
    if (fallbackText.trim()) return plainSegments(fallbackText, urls)
    source = source.replace(expandPattern, '')
  }
  const segments: WeiboContentSegment[] = []
  let cursor = 0
  const pushText = (value: string) => {
    const text = decodeEntities(value.replace(tagPattern, ''))
    if (!text) return
    const previous = segments[segments.length - 1]
    if (previous?.type === 'text') previous.text += text
    else segments.push({ type: 'text', text })
  }
  for (const match of source.matchAll(tokenPattern)) {
    const start = match.index ?? 0
    if (start > cursor) pushText(source.slice(cursor, start))
    if (match[0].toLowerCase().startsWith('<a')) {
      const attributes = match[1] || ''
      const inner = match[2] || ''
      const href = resolveHref(extractAttribute(attributes, 'href'))
      const label = innerText(inner) || extractAttribute(inner, 'alt') || '网页链接'
      if (href && isMention(href, label)) {
        segments.push({ type: 'mention', text: label.startsWith('@') ? label : `@${label}`, href })
      } else if (href) {
        const icon = iconClassPattern.test(inner) ? normalizeIconURL(resolveHref(extractAttribute(inner, 'src'))) : ''
        segments.push(icon ? { type: 'link', text: label, href, icon } : { type: 'link', text: label, href })
      } else {
        pushText(label)
      }
    } else if (match[0].toLowerCase().startsWith('<br')) {
      pushText('\n')
    } else {
      const alt = extractAttribute(match[3] || '', 'alt') || extractAttribute(match[3] || '', 'title')
      if (alt) pushText(alt)
    }
    cursor = start + match[0].length
  }
  if (cursor < source.length) pushText(source.slice(cursor))
  return segments
}

function plainSegments(content: string, urls: WeiboContentURL[] = []): WeiboContentSegment[] {
  const text = content || ''
  const segments: WeiboContentSegment[] = []
  const urlInfo = new Map<string, WeiboContentURL>()
  for (const entry of urls) {
    for (const value of [entry.shortUrl, entry.longUrl]) {
      const key = normalizeURL(value)
      if (key) urlInfo.set(key, entry)
    }
  }
  let cursor = 0
  const pushText = (value: string) => {
    if (!value) return
    const previous = segments[segments.length - 1]
    if (previous?.type === 'text') previous.text += value
    else segments.push({ type: 'text', text: value })
  }
  for (const match of text.matchAll(plainPattern)) {
    const start = match.index ?? 0
    if (start > cursor) pushText(text.slice(cursor, start))
    if (match[1]) {
      const url = match[0].replace(trailingURLPunctuation, '')
      if (url) {
        const info = urlInfo.get(normalizeURL(url))
        const href = info?.longUrl || info?.shortUrl || url
        const text = info?.title || url
        segments.push(info?.icon ? { type: 'link', text, href, icon: normalizeIconURL(info.icon) } : { type: 'link', text, href })
        cursor = start + url.length
        continue
      }
    }
    const mention = match[0]
    segments.push({ type: 'mention', text: mention, href: `https://weibo.com/n/${mention.slice(1)}` })
    cursor = start + mention.length
  }
  if (cursor < text.length) pushText(text.slice(cursor))
  return segments
}

// Weibo's url_struct points at color card icons that no longer exist; the
// client uses the "_default" variants. Keep other icon URLs untouched.
function normalizeIconURL(value?: string) {
  const icon = (value || '').trim()
  if (!icon || /_default\.(png|webp|jpe?g)$/i.test(icon)) return icon
  return icon.replace(/\/timeline_card_small_(weibo|photo|video|web|article)\.(png|webp|jpe?g)$/i, '/timeline_card_small_$1_default.$2')
}

function normalizeURL(value?: string) {
  return (value || '').trim().replace(/^https?:\/\//i, '').replace(/\/+$/, '')
}

function innerText(inner: string) {
  return decodeEntities(inner.replace(/<img\b[^>]*>/gi, '').replace(tagPattern, '')).trim()
}

function isMention(href: string, label: string) {
  return /(^|\/)n\//.test(href) || label.startsWith('@')
}

function resolveHref(value: string) {
  const href = value.trim()
  if (!href) return ''
  if (href.startsWith('//')) return `https:${href}`
  if (href.startsWith('/')) return `https://weibo.com${href}`
  return /^https?:\/\//i.test(href) ? href : ''
}

function extractAttribute(source: string, name: string) {
  const match = source.match(new RegExp(`\\b${name}\\s*=\\s*(?:"([^"]*)"|'([^']*)'|([^\\s>]+))`, 'i'))
  return match ? (match[1] ?? match[2] ?? match[3] ?? '') : ''
}

function decodeEntities(value: string) {
  return value
    .replace(/&#x([0-9a-f]+);/gi, (_, hex: string) => String.fromCodePoint(parseInt(hex, 16)))
    .replace(/&#(\d+);/g, (_, code: string) => String.fromCodePoint(Number(code)))
    .replace(/&nbsp;/g, ' ')
    .replace(/&quot;/g, '"')
    .replace(/&#39;|&apos;/g, "'")
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&amp;/g, '&')
}
