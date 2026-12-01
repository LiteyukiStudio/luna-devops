import type { ReactNode } from 'react'
import type { StatusTone } from '@/components/common/status-tone'
import { useTranslation } from 'react-i18next'
import { statusToneFor } from '@/components/common/status-tone'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

/**
 * 资源状态的统一小徽标。
 * 用于角色、状态、scope 等短文本标签；涉及健康、任务、启停、校验等状态时传入 tone。
 * 复杂状态说明或带操作的提示请使用 Alert/Card 组合。
 */
export function StatusBadge({
  children,
  className,
  dot,
  tone,
}: {
  children: ReactNode
  className?: string
  dot?: boolean
  tone?: StatusTone
}) {
  const showDot = dot ?? Boolean(tone && tone !== 'neutral')
  return (
    <Badge className={cn(tone ? statusToneClassName(tone) : undefined, className)}>
      {showDot && tone && <span aria-hidden="true" className={cn('size-1.5 shrink-0 rounded-full', statusDotClassName(tone))} />}
      {isTextOnlyContent(children) ? <span className="min-w-0 truncate">{children}</span> : children}
    </Badge>
  )
}

function isTextOnlyContent(node: ReactNode): boolean {
  if (node === null || node === undefined || typeof node === 'boolean')
    return true
  if (typeof node === 'string' || typeof node === 'number')
    return true
  if (Array.isArray(node))
    return node.every(isTextOnlyContent)
  return false
}

/**
 * 按状态值自动着色的徽标。
 * 用于集群健康状态、构建/部署任务状态、Webhook/DNS/证书/镜像扫描等状态列。
 * 翻译优先读取 labelKeyPrefix.value；未提供时读取 common.value；缺失时回退原始值。
 */
export function StatusValueBadge({
  label,
  labelKeyPrefix,
  value,
}: {
  label?: ReactNode
  labelKeyPrefix?: string
  value: string
}) {
  const { t } = useTranslation()
  const normalized = value.trim()
  const commonLabelKey = `common.${statusI18nKey(normalized)}`
  const translated = label ?? (labelKeyPrefix
    ? t(`${labelKeyPrefix}.${normalized}`, { defaultValue: t(commonLabelKey, { defaultValue: normalized }) })
    : t(commonLabelKey, { defaultValue: normalized }))

  return <StatusBadge tone={statusToneFor(normalized)}>{translated}</StatusBadge>
}

function statusI18nKey(value: string) {
  return value.replace(/-([a-z])/g, (_, char: string) => char.toUpperCase())
}

function statusToneClassName(tone: StatusTone) {
  switch (tone) {
    case 'success':
      return 'border-transparent bg-success-subtle text-success'
    case 'warning':
      return 'border-transparent bg-warning-subtle text-warning'
    case 'danger':
      return 'border-transparent bg-danger-subtle text-danger'
    case 'info':
      return 'border-transparent bg-info-subtle text-info'
    case 'neutral':
      return 'border-transparent bg-muted text-muted-foreground'
  }
}

function statusDotClassName(tone: StatusTone) {
  switch (tone) {
    case 'success':
      return 'bg-success-solid'
    case 'warning':
      return 'bg-warning-solid'
    case 'danger':
      return 'bg-danger-solid'
    case 'info':
      return 'bg-info-solid'
    case 'neutral':
      return 'bg-muted-foreground/70'
  }
}
