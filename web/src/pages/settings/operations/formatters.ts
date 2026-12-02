export function runStatusTone(status: string): 'success' | 'danger' | 'warning' | 'neutral' {
  if (status === 'completed')
    return 'success'
  if (status === 'failed' || status === 'canceled' || status === 'expired')
    return 'danger'
  if (status.startsWith('waiting_'))
    return 'warning'
  return 'neutral'
}

export function successRateTone(value: number): 'success' | 'warning' | 'danger' {
  if (value >= 95)
    return 'success'
  if (value >= 85)
    return 'warning'
  return 'danger'
}

export function formatSpanDuration(value: number) {
  if (value <= 0)
    return '0 ms'
  return value < 1 ? `${Math.round(value * 1000)} μs` : value < 1000 ? `${value.toFixed(value < 10 ? 2 : 1)} ms` : `${(value / 1000).toFixed(2)} s`
}

export function formatOperationsNumber(
  value: number | undefined,
  options?: { fallback?: string, language?: string, maximumFractionDigits?: number },
) {
  if (value === undefined)
    return options?.fallback ?? '0'
  return new Intl.NumberFormat(
    options?.language,
    options?.maximumFractionDigits !== undefined ? { maximumFractionDigits: options.maximumFractionDigits } : undefined,
  ).format(value)
}
