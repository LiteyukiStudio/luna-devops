import type { TFunction } from 'i18next'
import type { NotificationChannel, NotificationRule } from '@/api'
import type { DataListColumn } from '@/components/common/data-list'
import { StatusBadge, StatusValueBadge } from '@/components/common/status-badge'
import { formatSmartDateTime } from '@/components/common/time-format'
import { decodeStringList, NOTIFICATION_PAGE_SIZE } from './notification-models'

export function notificationEnabledColumn<T extends { enabled: boolean }>(t: TFunction): DataListColumn<T> {
  return {
    key: 'enabled',
    header: t('common.status'),
    width: 'status',
    render: item => (
      <StatusBadge tone={item.enabled ? 'success' : 'neutral'}>
        {item.enabled ? t('common.enabled') : t('common.disabled')}
      </StatusBadge>
    ),
  }
}

export function notificationLastDeliveryColumn(t: TFunction): DataListColumn<NotificationChannel> {
  return {
    key: 'lastDeliveryStatus',
    header: t('notificationsPage.lastDelivery'),
    width: 'normal',
    render: item => item.lastDeliveryStatus
      ? (
          <div className="min-w-0">
            <StatusValueBadge value={item.lastDeliveryStatus} />
            {item.lastDeliveredAt && (
              <p className="mt-0.5 truncate text-xs text-muted-foreground">
                {formatSmartDateTime(item.lastDeliveredAt, t)}
              </p>
            )}
          </div>
        )
      : '-',
  }
}

export function notificationRuleThrottlingColumn(t: TFunction): DataListColumn<NotificationRule> {
  return {
    key: 'throttling',
    header: t('notificationsPage.throttlingSectionTitle'),
    width: 'normal',
    render: (item) => {
      const max = item.maxReminders ?? 3
      const interval = item.remindIntervalMinutes ?? 60
      return (
        <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
          <span>
            {max === 0 || interval === 0
              ? t('notificationsPage.throttleOnceSummary')
              : t('notificationsPage.throttleRepeatSummary', { max, minutes: interval })}
          </span>
          {item.notifyOnRecovery !== false && (
            <StatusBadge tone="info">{t('notificationsPage.recoveryBadge')}</StatusBadge>
          )}
        </div>
      )
    },
  }
}

export function notificationRuleChannelsColumn(t: TFunction): DataListColumn<NotificationRule> {
  return {
    key: 'channels',
    header: t('notificationsPage.channels'),
    width: 'compact',
    render: item => decodeStringList(item.channelIdsJson).length,
  }
}

export function buildNotificationPagination(
  data: { page?: number, pageSize?: number, total?: number, totalPages?: number } | undefined,
  page: number,
  onPageChange: (page: number) => void,
  t: TFunction,
  options?: {
    defaultPageSize?: number
    pageSize?: number
    syncSearchParams?: boolean
    onPageSizeChange?: (pageSize: number) => void
  },
) {
  const total = data?.total ?? 0
  if (total === 0)
    return undefined
  const resolvedPage = data?.page ?? page
  const resolvedTotalPages = data?.totalPages ?? 1
  return {
    ...(options?.defaultPageSize !== undefined ? { defaultPageSize: options.defaultPageSize } : {}),
    ...(options?.syncSearchParams !== undefined ? { syncSearchParams: options.syncSearchParams } : {}),
    page: resolvedPage,
    pageSize: data?.pageSize ?? options?.pageSize ?? NOTIFICATION_PAGE_SIZE,
    total,
    totalPages: resolvedTotalPages,
    pageInfoLabel: t('notificationsPage.pageInfo', {
      page: resolvedPage,
      totalPages: resolvedTotalPages,
      total,
    }),
    onPageChange,
    ...(options?.onPageSizeChange ? { onPageSizeChange: options.onPageSizeChange } : {}),
  }
}
