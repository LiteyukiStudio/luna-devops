import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

type MotionDivProps = ComponentProps<'div'>

/**
 * 页面级轻量入场动画。
 * 用于路由页面或大块内容切换，避免每个页面重复声明 motion 参数。
 */
export function PageMotion({ className, ...props }: MotionDivProps) {
  return (
    <div
      className={cn('luna-page-motion', className)}
      {...props}
    />
  )
}
