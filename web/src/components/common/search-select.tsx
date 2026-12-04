import type { ReactNode } from 'react'
import { Check, ChevronDown, LoaderCircle, Search, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { cn } from '@/lib/utils'

export interface SearchSelectOption {
  label: string
  value: string
  description?: string
  disabled?: boolean
  icon?: ReactNode
  keywords?: string
}

export type SearchSelectSize = 'sm' | 'default'

interface SearchSelectCommonProps {
  'aria-describedby'?: string
  'aria-invalid'?: boolean | 'true' | 'false'
  'ariaLabel'?: string
  'className'?: string
  'disabled'?: boolean
  'emptyLabel'?: string
  'error'?: boolean
  'filterLocally'?: boolean
  'id'?: string
  'limited'?: boolean
  'loading'?: boolean
  'maxVisible'?: number
  'options': SearchSelectOption[]
  'placeholder'?: string
  'search'?: string
  'searchPlaceholder'?: string
  'size'?: SearchSelectSize
  'onSearchChange'?: (value: string) => void
}

interface SearchSelectProps extends SearchSelectCommonProps {
  allowCustomValue?: boolean
  customValueDescription?: string
  customValueLabel?: (value: string) => string
  value: string
  onValueChange: (value: string) => void
}

interface SearchMultiSelectProps extends SearchSelectCommonProps {
  pruneUnknownValues?: boolean
  selectedLabel?: (options: SearchSelectOption[]) => string
  value: string[]
  onValueChange: (value: string[]) => void
}

/**
 * 可搜索的单选基础组件。
 * 资源候选较多或需要远程搜索时使用；少量固定枚举继续使用 shadcn Select。
 */
export function SearchSelect({
  allowCustomValue,
  'aria-describedby': ariaDescribedBy,
  'aria-invalid': ariaInvalid,
  ariaLabel,
  className,
  customValueDescription,
  customValueLabel,
  disabled,
  emptyLabel,
  error,
  filterLocally,
  id,
  limited,
  loading,
  maxVisible = 50,
  options,
  placeholder,
  search,
  searchPlaceholder,
  size = 'default',
  value,
  onSearchChange,
  onValueChange,
}: SearchSelectProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const searchState = useSearchState(search, onSearchChange)
  const visibleOptions = useVisibleOptions(options, searchState.value, maxVisible, filterLocally ?? search === undefined)
  const selected = options.find(option => option.value === value)
  const trimmedValue = value.trim()
  const hasCustomValue = Boolean(allowCustomValue && !selected && trimmedValue)
  const hasValue = Boolean(selected || hasCustomValue)
  const trimmedSearch = searchState.value.trim()
  const hasExactMatch = trimmedSearch !== '' && (
    options.some(option => option.value === trimmedSearch)
    || visibleOptions.items.some(option => option.value === trimmedSearch)
  )
  const customOption: SearchSelectOption | null = allowCustomValue && trimmedSearch && !hasExactMatch
    ? {
        label: customValueLabel ? customValueLabel(trimmedSearch) : trimmedSearch,
        value: trimmedSearch,
        description: customValueDescription,
      }
    : null
  const isLimited = limited || visibleOptions.total > visibleOptions.items.length
  const showTriggerLoading = Boolean(loading && !hasValue && (options.length === 0 || Boolean(value)))
  const showTriggerError = Boolean(!loading && error && !hasValue && (options.length === 0 || Boolean(value)))

  function selectOption(nextValue: string) {
    onValueChange(nextValue)
    setOpen(false)
  }

  function handleSearchEnter() {
    if (!trimmedSearch)
      return
    const exactOption = visibleOptions.items.find(option => option.value === trimmedSearch && !option.disabled)
    if (exactOption) {
      selectOption(exactOption.value)
      return
    }
    if (visibleOptions.items.length === 1 && !visibleOptions.items[0].disabled && !customOption) {
      selectOption(visibleOptions.items[0].value)
      return
    }
    if (visibleOptions.items.length === 0 && customOption)
      selectOption(customOption.value)
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <SelectTriggerButton
        aria-describedby={ariaDescribedBy}
        aria-invalid={ariaInvalid}
        ariaLabel={ariaLabel ?? (id ? undefined : (placeholder ?? t('common.select')))}
        className={className}
        disabled={disabled}
        id={id}
        open={open}
        placeholder={!hasValue}
        size={size}
      >
        {showTriggerLoading
          ? (
              <>
                <LoaderCircle aria-hidden="true" className={cn(size === 'sm' ? 'size-3.5' : 'size-4', 'shrink-0 animate-spin text-muted-foreground motion-reduce:animate-none')} />
                <span className="min-w-0 flex-1 truncate text-left">{t('common.loading')}</span>
              </>
            )
          : showTriggerError
            ? <span className="min-w-0 flex-1 truncate text-left">{t('common.unavailable')}</span>
            : (
                <>
                  {selected?.icon}
                  <span className={cn('min-w-0 flex-1 truncate text-left', hasCustomValue && 'font-mono')}>
                    {selected?.label ?? (hasCustomValue ? trimmedValue : (placeholder ?? t('common.select')))}
                  </span>
                </>
              )}
      </SelectTriggerButton>
      <SearchOptionsContent
        customOptionNode={customOption
          ? (
              <SearchOptionButton
                key={`__custom__:${customOption.value}`}
                checked={customOption.value === trimmedValue}
                option={customOption}
                size={size}
                onSelect={() => selectOption(customOption.value)}
              />
            )
          : undefined}
        emptyLabel={emptyLabel}
        error={error}
        isLimited={isLimited}
        loading={loading}
        options={visibleOptions.items}
        search={searchState.value}
        searchPlaceholder={searchPlaceholder}
        size={size}
        onSearchChange={searchState.onChange}
        onSearchEnter={handleSearchEnter}
        renderOption={option => (
          <SearchOptionButton
            key={option.value}
            checked={option.value === value}
            option={option}
            size={size}
            onSelect={() => selectOption(option.value)}
          />
        )}
      />
    </Popover>
  )
}

/**
 * 可搜索的多选基础组件。
 * 项目空间、用户、应用、部署配置和列表筛选等多值场景应在业务包装器中复用此组件。
 */
export function SearchMultiSelect({
  'aria-describedby': ariaDescribedBy,
  'aria-invalid': ariaInvalid,
  ariaLabel,
  className,
  disabled,
  emptyLabel,
  error,
  filterLocally,
  id,
  limited,
  loading,
  maxVisible = 50,
  options,
  placeholder,
  pruneUnknownValues,
  search,
  searchPlaceholder,
  selectedLabel,
  size = 'default',
  value,
  onSearchChange,
  onValueChange,
}: SearchMultiSelectProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const searchState = useSearchState(search, onSearchChange)
  const filterLocallyResolved = filterLocally ?? search === undefined
  const visibleOptions = useVisibleOptions(options, searchState.value, maxVisible, filterLocallyResolved)
  const selectedValues = useMemo(() => new Set(value), [value])
  const selectedOptions = useMemo(() => options.filter(option => selectedValues.has(option.value)), [options, selectedValues])
  const isLimited = limited || visibleOptions.total > visibleOptions.items.length
  const isRemoteFiltered = !filterLocallyResolved && searchState.value.trim().length > 0
  const shouldPruneUnknown = Boolean(pruneUnknownValues) && !loading && !error && !limited && !isRemoteFiltered
  const showTriggerLoading = Boolean(loading && selectedOptions.length === 0 && (options.length === 0 || value.length > 0))
  const showTriggerError = Boolean(!loading && error && selectedOptions.length === 0 && (options.length === 0 || value.length > 0))
  const label = selectedLabel?.(selectedOptions)
    ?? (selectedOptions.length === 1 ? selectedOptions[0]?.label : '')
    ?? ''
  const summary = label || (selectedOptions.length > 1 ? t('common.selectedCount', { count: selectedOptions.length }) : placeholder ?? t('common.select'))

  function toggleValue(option: SearchSelectOption) {
    if (option.disabled)
      return
    const next = new Set(value)
    if (next.has(option.value))
      next.delete(option.value)
    else
      next.add(option.value)
    const knownValues = options.filter(item => next.has(item.value)).map(item => item.value)
    const unknownValues = shouldPruneUnknown
      ? []
      : value.filter(item => next.has(item) && !options.some(optionItem => optionItem.value === item))
    onValueChange([...unknownValues, ...knownValues])
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <SelectTriggerButton
        aria-describedby={ariaDescribedBy}
        aria-invalid={ariaInvalid}
        ariaLabel={ariaLabel ?? (id ? undefined : (placeholder ?? t('common.select')))}
        className={className}
        disabled={disabled}
        id={id}
        open={open}
        placeholder={selectedOptions.length === 0}
        size={size}
      >
        {showTriggerLoading
          ? (
              <>
                <LoaderCircle aria-hidden="true" className={cn(size === 'sm' ? 'size-3.5' : 'size-4', 'shrink-0 animate-spin text-muted-foreground motion-reduce:animate-none')} />
                <span className="min-w-0 flex-1 truncate text-left">{t('common.loading')}</span>
              </>
            )
          : showTriggerError
            ? <span className="min-w-0 flex-1 truncate text-left">{t('common.unavailable')}</span>
            : <span className="min-w-0 flex-1 truncate text-left">{summary}</span>}
      </SelectTriggerButton>
      <SearchOptionsContent
        emptyLabel={emptyLabel}
        error={error}
        footer={(selectedOptions.length > 0 || (shouldPruneUnknown && value.length > 0)) && (
          <div className="flex items-center justify-between gap-3 border-t border-border px-3 py-2 text-xs text-muted-foreground">
            <span>{t('common.selectedCount', { count: selectedOptions.length })}</span>
            <Button className="h-auto gap-1 p-0 text-xs font-normal text-foreground hover:bg-transparent hover:text-primary-text [&_svg]:size-3.5" type="button" variant="ghost" onClick={() => onValueChange([])}>
              <X className="size-3.5" />
              {t('common.clearSelection')}
            </Button>
          </div>
        )}
        isLimited={isLimited}
        loading={loading}
        options={visibleOptions.items}
        search={searchState.value}
        searchPlaceholder={searchPlaceholder}
        size={size}
        onSearchChange={searchState.onChange}
        renderOption={option => (
          <SearchOptionButton
            key={option.value}
            checked={selectedValues.has(option.value)}
            checkbox
            option={option}
            size={size}
            onSelect={() => toggleValue(option)}
          />
        )}
      />
    </Popover>
  )
}

function SelectTriggerButton({
  'aria-describedby': ariaDescribedBy,
  'aria-invalid': ariaInvalid,
  ariaLabel,
  children,
  className,
  disabled,
  id,
  open,
  placeholder,
  size,
}: {
  'aria-describedby'?: string
  'aria-invalid'?: boolean | 'true' | 'false'
  'ariaLabel'?: string
  'children': ReactNode
  'className'?: string
  'disabled'?: boolean
  'id'?: string
  'open': boolean
  'placeholder': boolean
  'size': SearchSelectSize
}) {
  return (
    <PopoverTrigger asChild>
      <Button
        aria-describedby={ariaDescribedBy}
        aria-expanded={open}
        aria-invalid={ariaInvalid}
        aria-label={ariaLabel}
        className={cn(
          'w-full justify-between rounded-control font-normal aria-invalid:border-danger aria-invalid:ring-danger/20',
          size === 'sm' ? 'h-8 px-2.5 text-xs' : 'h-9 px-3 text-sm',
          className,
        )}
        disabled={disabled}
        id={id}
        type="button"
        variant="outline"
      >
        <span className={cn('flex min-w-0 flex-1 items-center gap-2', placeholder && 'text-muted-foreground')}>{children}</span>
        <ChevronDown className={cn(size === 'sm' ? 'size-3.5' : 'size-4', 'shrink-0 text-muted-foreground transition-transform', open && 'rotate-180')} />
      </Button>
    </PopoverTrigger>
  )
}

function SearchOptionsContent({ customOptionNode, emptyLabel, error, footer, isLimited, loading, options, renderOption, search, searchPlaceholder, size, onSearchChange, onSearchEnter }: {
  customOptionNode?: ReactNode
  emptyLabel?: string
  error?: boolean
  footer?: ReactNode
  isLimited: boolean
  loading?: boolean
  options: SearchSelectOption[]
  renderOption: (option: SearchSelectOption) => ReactNode
  search: string
  searchPlaceholder?: string
  size: SearchSelectSize
  onSearchChange: (value: string) => void
  onSearchEnter?: () => void
}) {
  const { t } = useTranslation()
  return (
    <PopoverContent
      align="start"
      className="grid max-h-80 w-[var(--radix-popover-trigger-width)] min-w-64 grid-rows-[auto_minmax(0,1fr)_auto] overflow-hidden p-0"
      sideOffset={6}
    >
      <div className={cn('flex items-center gap-2 border-b border-border/80', size === 'sm' ? 'px-2.5 py-1.5' : 'px-3 py-2')}>
        <Search className={cn(size === 'sm' ? 'size-3.5' : 'size-4', 'shrink-0 text-muted-foreground')} />
        <Input
          autoFocus
          className={cn('rounded-container border-0 px-0 shadow-none focus-visible:ring-0', size === 'sm' ? 'h-7 text-xs' : 'h-8 text-sm')}
          placeholder={searchPlaceholder ?? t('common.search')}
          value={search}
          onChange={event => onSearchChange(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter' && onSearchEnter) {
              event.preventDefault()
              onSearchEnter()
            }
          }}
        />
      </div>
      <div className="min-h-0 overflow-y-auto overscroll-contain p-1.5" onWheel={event => event.stopPropagation()}>
        {loading && <p className={cn('px-3 py-2 text-muted-foreground', size === 'sm' ? 'text-xs' : 'text-sm')} role="status">{t('common.loading')}</p>}
        {!loading && error && options.length === 0 && !customOptionNode && <p className={cn('px-3 py-2 text-danger', size === 'sm' ? 'text-xs' : 'text-sm')} role="alert">{t('common.unavailable')}</p>}
        {!loading && !error && options.length === 0 && !customOptionNode && <p className={cn('px-3 py-2 text-muted-foreground', size === 'sm' ? 'text-xs' : 'text-sm')}>{emptyLabel ?? t('common.noOptions')}</p>}
        {!loading && options.map(renderOption)}
        {customOptionNode}
        {!loading && isLimited && <p className="px-3 py-2 text-xs text-muted-foreground">{t('common.searchSelectLimited', { count: options.length })}</p>}
      </div>
      {footer || <span />}
    </PopoverContent>
  )
}

function SearchOptionButton({ checked, checkbox, option, size, onSelect }: {
  checked: boolean
  checkbox?: boolean
  option: SearchSelectOption
  size: SearchSelectSize
  onSelect: () => void
}) {
  return (
    <Button
      className={cn(
        'h-auto w-full min-w-0 justify-start gap-2 whitespace-normal rounded-md text-left font-normal hover:bg-muted disabled:cursor-not-allowed disabled:opacity-50',
        size === 'sm' ? 'px-2 py-1.5 text-xs' : 'px-3 py-2 text-sm',
      )}
      disabled={option.disabled}
      type="button"
      variant="ghost"
      onClick={onSelect}
    >
      {checkbox && (
        <span className={cn('flex shrink-0 items-center justify-center rounded border border-border', size === 'sm' ? 'size-3.5' : 'size-4', checked && 'border-primary bg-primary text-primary-foreground')}>
          {checked && <Check className={size === 'sm' ? '!size-2.5' : '!size-3'} />}
        </span>
      )}
      {option.icon}
      <span className="min-w-0 flex-1">
        <span className="block truncate font-medium">{option.label}</span>
        {option.description && <span className="block truncate text-xs text-muted-foreground">{option.description}</span>}
      </span>
      {!checkbox && checked && <Check className={cn(size === 'sm' ? '!size-3.5' : '!size-4', 'shrink-0 text-primary-text')} />}
    </Button>
  )
}

function useSearchState(search: string | undefined, onSearchChange: ((value: string) => void) | undefined) {
  const [localSearch, setLocalSearch] = useState('')
  return {
    value: search ?? localSearch,
    onChange: onSearchChange ?? setLocalSearch,
  }
}

function useVisibleOptions(options: SearchSelectOption[], search: string, maxVisible: number, filterLocally: boolean) {
  return useMemo(() => {
    const keyword = search.trim().toLowerCase()
    const filtered = filterLocally && keyword
      ? options.filter(option => [option.label, option.description, option.keywords].some(value => value?.toLowerCase().includes(keyword)))
      : options
    return {
      items: filtered.slice(0, maxVisible),
      total: filtered.length,
    }
  }, [filterLocally, maxVisible, options, search])
}
