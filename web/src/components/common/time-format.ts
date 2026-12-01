import type { TFunction } from 'i18next'
import i18next from '@/i18n'

/** 相对时间展示阈值（档位 A）：24 小时内展示相对时间，超过后切换为本地化绝对时间。 */
export const RELATIVE_TIME_THRESHOLD_MS = 24 * 60 * 60 * 1000
/** 允许的轻微服务/客户端时钟偏差与全局 30 秒心跳桶宽容度；超过此值视为真正的未来时间（如过期时间）而展示绝对时间。 */
const RELATIVE_FUTURE_SKEW_TOLERANCE_MS = 60_000
/** 1～3 小时内展示“X 小时 Y 分钟前”（整点省略分钟），3～23 小时展示简洁“X 小时前”。 */
const DETAILED_HOURS_THRESHOLD = 3

type DateFormatKind = 'absolute' | 'precise' | 'sameYear'

const formatterCache = new Map<string, Intl.DateTimeFormat>()

function resolveLocale(locale?: string): string {
  return locale || i18next.resolvedLanguage || i18next.language || 'en-US'
}

function getDateTimeFormatter(locale: string, kind: DateFormatKind): Intl.DateTimeFormat {
  const key = `${locale}:${kind}`
  const cached = formatterCache.get(key)
  if (cached)
    return cached

  let options: Intl.DateTimeFormatOptions
  switch (kind) {
    case 'sameYear':
      options = {
        day: 'numeric',
        hour: '2-digit',
        hourCycle: 'h23',
        minute: '2-digit',
        month: 'short',
      }
      break
    case 'precise':
      options = {
        day: 'numeric',
        hour: '2-digit',
        hourCycle: 'h23',
        minute: '2-digit',
        month: 'short',
        second: '2-digit',
        timeZoneName: 'short',
        year: 'numeric',
      }
      break
    case 'absolute':
    default:
      options = {
        day: 'numeric',
        hour: '2-digit',
        hourCycle: 'h23',
        minute: '2-digit',
        month: 'short',
        year: 'numeric',
      }
      break
  }

  let formatter: Intl.DateTimeFormat
  try {
    formatter = new Intl.DateTimeFormat(locale, options)
  }
  catch {
    formatter = new Intl.DateTimeFormat('en-US', options)
  }
  formatterCache.set(key, formatter)
  return formatter
}

/**
 * 判断时间是否处于 24 小时相对时间窗口内（用于决定 <TimeText> 是否需要订阅自动刷新时钟）。
 */
export function isWithinRelativeTimeWindow(value: string | undefined, nowMs = Date.now()): boolean {
  const date = parseDateTime(value)
  if (!date)
    return false
  const elapsedMs = nowMs - date.getTime()
  return elapsedMs >= -RELATIVE_FUTURE_SKEW_TOLERANCE_MS && elapsedMs < RELATIVE_TIME_THRESHOLD_MS
}

/**
 * 统一的“智能时间”显示（档位 A）：
 * - 24 小时内：刚刚 / N 分钟前 / 1~2 小时带分钟（整点省分钟）/ 3~23 小时整数小时前；
 * - 超过 24 小时（或未来时间）：本地化绝对时间（同年省略年份，跨年补全年份）。
 * 适用于首页、构建记录、部署记录、事件流、通知投递、站内信等关注时效性的场景。
 */
export function formatSmartDateTime(
  value: string | undefined,
  t: TFunction,
  fallback = '-',
  locale?: string,
  nowMs = Date.now(),
): string {
  const date = parseDateTime(value)
  if (!date)
    return fallback
  const elapsedMs = nowMs - date.getTime()
  if (elapsedMs >= -RELATIVE_FUTURE_SKEW_TOLERANCE_MS && elapsedMs < RELATIVE_TIME_THRESHOLD_MS)
    return formatRelativeElapsed(elapsedMs, t)

  const resolvedLocale = resolveLocale(locale)
  const sameYear = date.getFullYear() === new Date(nowMs).getFullYear()
  return getDateTimeFormatter(resolvedLocale, sameYear ? 'sameYear' : 'absolute').format(date)
}

/**
 * 统一本地化绝对时间显示（含年份、精确到分钟，24 小时制）。
 * 用于创建时间、过期时间、审计与账单等需要稳定时间锚点的位置。
 */
export function formatAbsoluteDateTime(value: string | undefined, fallback = '-', locale?: string): string {
  const date = parseDateTime(value)
  if (!date)
    return fallback
  return getDateTimeFormatter(resolveLocale(locale), 'absolute').format(date)
}

/**
 * 统一高精度本地化绝对时间（含年份、秒数与本地时区）。
 * 用于悬浮提示（Tooltip/title）以及工具调用、对话轮次等排障明细。
 */
export function formatPreciseDateTime(value: string | undefined, fallback = '-', locale?: string): string {
  const date = parseDateTime(value)
  if (!date)
    return fallback
  return getDateTimeFormatter(resolveLocale(locale), 'precise').format(date)
}

/**
 * 统一耗时格式化，按当前语言显示时/分/秒或 h/m/s。
 * 用于构建、部署、网关任务等有 startedAt/finishedAt 的执行记录。
 */
export function formatElapsedDuration(startValue: string | undefined, endValue: string | undefined, running: boolean, t: TFunction) {
  const startedAt = parseDateTime(startValue)
  if (!startedAt)
    return ''
  const finishedAt = parseDateTime(endValue) ?? (running ? new Date() : null)
  if (!finishedAt)
    return ''
  return formatDurationSeconds(Math.max(0, Math.floor((finishedAt.getTime() - startedAt.getTime()) / 1000)), t)
}

/**
 * 格式化毫秒级短耗时；工具调用等紧凑状态使用毫秒，超过一秒后切换为本地化秒数。
 */
export function formatMillisecondsDuration(durationMs: number, locale: string): string {
  if (durationMs < 1000)
    return `${Math.round(durationMs)} ms`
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(durationMs / 1000)} s`
}

function formatRelativeElapsed(elapsedMs: number, t: TFunction): string {
  const totalMinutes = Math.max(0, Math.floor(elapsedMs / 60000))
  const hours = Math.floor(totalMinutes / 60)
  const minutes = totalMinutes % 60
  if (hours >= DETAILED_HOURS_THRESHOLD)
    return t('time.relativeHoursAgo', { hours })
  if (hours > 0) {
    return minutes > 0
      ? t('time.relativeHoursMinutesAgo', { hours, minutes })
      : t('time.relativeHoursAgo', { hours })
  }
  if (minutes > 0)
    return t('time.relativeMinutesAgo', { minutes })
  return t('time.relativeJustNow')
}

function formatDurationSeconds(elapsedSeconds: number, t: TFunction) {
  const hours = Math.floor(elapsedSeconds / 3600)
  const minutes = Math.floor((elapsedSeconds % 3600) / 60)
  const seconds = elapsedSeconds % 60
  if (hours > 0)
    return t('time.durationHoursMinutesSeconds', { hours, minutes, seconds })
  return t('time.durationMinutesSeconds', { minutes, seconds })
}

function parseDateTime(value?: string) {
  if (!value)
    return null
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? null : date
}
