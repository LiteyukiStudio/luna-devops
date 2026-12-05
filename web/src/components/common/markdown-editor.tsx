import type { TextareaHTMLAttributes } from 'react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MarkdownContent } from '@/components/common/markdown-content'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { cn } from '@/lib/utils'

export interface MarkdownEditorProps {
  value: string
  onChange: (value: string) => void
  onBlur?: () => void
  allowImages?: boolean
  className?: string
  disabled?: boolean
  minHeightClassName?: string
  placeholder?: string
  previewEmptyText?: string
  previewLabel?: string
  rows?: number
  textareaProps?: Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, 'className' | 'disabled' | 'onBlur' | 'onChange' | 'placeholder' | 'rows' | 'value'>
  writeLabel?: string
}

/** 通用 Markdown 编辑器（编写 / 预览双标签，复用 MarkdownContent 渲染）。 */
export function MarkdownEditor({
  allowImages = false,
  className,
  disabled,
  minHeightClassName = 'min-h-48',
  onBlur,
  onChange,
  placeholder,
  previewEmptyText,
  previewLabel,
  rows,
  textareaProps,
  value,
  writeLabel,
}: MarkdownEditorProps) {
  const { t } = useTranslation()
  const [tab, setTab] = useState<'write' | 'preview'>('write')

  return (
    <Tabs className={className} value={tab} onValueChange={next => setTab(next as 'write' | 'preview')}>
      <TabsList className="mb-2 h-8">
        <TabsTrigger className="text-xs" value="write">
          {writeLabel ?? t('common.markdownEditor.writeTab')}
        </TabsTrigger>
        <TabsTrigger className="text-xs" value="preview">
          {previewLabel ?? t('common.markdownEditor.previewTab')}
        </TabsTrigger>
      </TabsList>
      <TabsContent className="mt-0" value="write">
        <Textarea
          {...textareaProps}
          className={cn('font-mono text-xs', minHeightClassName)}
          disabled={disabled}
          placeholder={placeholder ?? t('common.markdownEditor.placeholder')}
          rows={rows}
          value={value}
          onBlur={onBlur}
          onChange={event => onChange(event.target.value)}
        />
      </TabsContent>
      <TabsContent className="mt-0" value="preview">
        <div className={cn('rounded-control border border-border bg-muted/20 p-3', minHeightClassName)}>
          {value.trim()
            ? <MarkdownContent allowImages={allowImages}>{value}</MarkdownContent>
            : (
                <p className="text-xs text-muted-foreground">
                  {previewEmptyText ?? t('common.markdownEditor.previewEmpty')}
                </p>
              )}
        </div>
      </TabsContent>
    </Tabs>
  )
}
