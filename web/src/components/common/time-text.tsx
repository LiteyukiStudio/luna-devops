import { useSyncExternalStore } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  formatAbsoluteDateTime,
  formatPreciseDateTime,
  formatSmartDateTime,
  isWithinRelativeTimeWindow,
} from './time-format'

const TICK_INTERVAL_MS = 30_000

function quantizeNow() {
  return Math.floor(Date.now() / TICK_INTERVAL_MS) * TICK_INTERVAL_MS
}

let currentTick = quantizeNow()
const listeners = new Set<() => void>()
let timerId: ReturnType<typeof setInterval> | null = null

function subscribeToClock(listener: () => void) {
  listeners.add(listener)
  if (timerId === null) {
    currentTick = quantizeNow()
    timerId = setInterval(() => {
      currentTick = quantizeNow()
      for (const notify of listeners)
        notify()
    }, TICK_INTERVAL_MS)
  }
  return () => {
    listeners.delete(listener)
    if (listeners.size === 0 && timerId !== null) {
      clearInterval(timerId)
      timerId = null
    }
  }
}

function subscribeNoop() {
  return () => {}
}

function getClockSnapshot() {
  if (timerId === null)
    currentTick = quantizeNow()
  return currentTick
}

export interface TimeTextProps {
  className?: string
  fallback?: string
  /** smart: 24h 内相对时间 + 超 24h 本地化绝对时间；absolute: 本地化绝对时间；precise: 精确到秒与时区。 */
  mode?: 'absolute' | 'precise' | 'smart'
  value: string | undefined
}

/**
 * 统一语义时间组件：输出 `<time dateTime>`，自带等宽数字排版与悬浮精确时间（到秒 + 时区）；
 * 处于 24 小时相对时间窗口内的 `smart` 实例共享同一个 30 秒量化心跳定时器自动更新。
 */
export function TimeText({
  className,
  fallback = '-',
  mode = 'smart',
  value,
}: TimeTextProps) {
  const { i18n, t } = useTranslation()
  // 使用同一份量化时钟快照判定是否订阅心跳与格式化文本，避免 24h 临界点分裂或长时间闲置后首帧过期。
  const snapshot = getClockSnapshot()
  const needsLiveTick = mode === 'smart' && isWithinRelativeTimeWindow(value, snapshot)
  const nowMs = useSyncExternalStore(
    needsLiveTick ? subscribeToClock : subscribeNoop,
    getClockSnapshot,
    getClockSnapshot,
  )

  const locale = i18n.resolvedLanguage || i18n.language
  const precise = formatPreciseDateTime(value, '', locale)
  if (!precise || !value)
    return <span className={className}>{fallback}</span>

  const text = mode === 'precise'
    ? precise
    : mode === 'absolute'
      ? formatAbsoluteDateTime(value, fallback, locale)
      : formatSmartDateTime(value, t, fallback, locale, nowMs)

  return (
    <time className={cn('whitespace-nowrap tabular-nums', className)} dateTime={value} title={precise}>
      {text}
    </time>
  )
}
