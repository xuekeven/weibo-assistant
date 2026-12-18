export type AppRoute =
  | { view: 'group'; groupId: string }
  | { view: 'posts'; uid: string }

function withTrailingSlash(base: string) {
  return base.endsWith('/') ? base : `${base}/`
}

export function parseAppRoute(pathname: string, base: string): AppRoute | null {
  const normalizedBase = withTrailingSlash(base)
  let relative = pathname
  if (relative.startsWith(normalizedBase)) relative = relative.slice(normalizedBase.length)
  else relative = relative.replace(/^\/+/, '')
  const match = relative.match(/^(group|user)\/([^/]+)\/?$/)
  if (!match) return null
  if (match[1] === 'group') {
    return /^\d+$/.test(match[2] ?? '') && match[2] !== '0' ? { view: 'group', groupId: match[2]! } : null
  }
  try {
    return { view: 'posts', uid: decodeURIComponent(match[2]!) }
  } catch {
    return null
  }
}

export function appRouteURL(route: AppRoute, base: string) {
  const normalizedBase = withTrailingSlash(base)
  return route.view === 'group' ? `${normalizedBase}group/${route.groupId}` : `${normalizedBase}user/${encodeURIComponent(route.uid)}`
}
