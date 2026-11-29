export function formatAIConversationTimestamp(value: string, language: string, now = new Date()) {
  const timestamp = new Date(value)
  if (Number.isNaN(timestamp.getTime()))
    return ''
  const sameYear = timestamp.getFullYear() === now.getFullYear()
  const sameDay = sameYear
    && timestamp.getMonth() === now.getMonth()
    && timestamp.getDate() === now.getDate()
  const dateOptions: Intl.DateTimeFormatOptions = sameDay
    ? {}
    : sameYear
      ? { month: 'short', day: 'numeric' }
      : { year: 'numeric', month: 'short', day: 'numeric' }
  return new Intl.DateTimeFormat(language, {
    ...dateOptions,
    hour: '2-digit',
    minute: '2-digit',
  }).format(timestamp)
}

/** 紧凑相对时间（如 5m / 3h / 6d / 2y），用于顶部会话下拉列表右对齐展示。 */
export function formatCompactAIConversationAge(value: string, now = new Date()) {
  const timestamp = new Date(value)
  if (Number.isNaN(timestamp.getTime()))
    return ''
  const diffSeconds = Math.max(0, Math.floor((now.getTime() - timestamp.getTime()) / 1000))
  if (diffSeconds < 60)
    return '1m'
  const minutes = Math.floor(diffSeconds / 60)
  if (minutes < 60)
    return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  if (hours < 24)
    return `${hours}h`
  const days = Math.floor(hours / 24)
  if (days < 365)
    return `${days}d`
  return `${Math.floor(days / 365)}y`
}

export type AIConversationRecency = 'today' | 'recent' | 'earlier'

const RECENT_DAYS = 7

/** 按本地日历把会话分为今天、7 天内与更早；保持输入顺序，空分组不返回。 */
export function groupAIConversationsByRecency<T extends { updatedAt: string }>(items: readonly T[], now = new Date()) {
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  const startOfRecent = new Date(now.getFullYear(), now.getMonth(), now.getDate() - (RECENT_DAYS - 1)).getTime()
  const groups: Record<AIConversationRecency, T[]> = { today: [], recent: [], earlier: [] }
  for (const item of items) {
    const updatedAt = new Date(item.updatedAt).getTime()
    const recency: AIConversationRecency = Number.isNaN(updatedAt) || updatedAt < startOfRecent
      ? 'earlier'
      : updatedAt >= startOfToday ? 'today' : 'recent'
    groups[recency].push(item)
  }
  return (['today', 'recent', 'earlier'] as const)
    .filter(recency => groups[recency].length > 0)
    .map(recency => ({ recency, items: groups[recency] }))
}
