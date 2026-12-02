import type { Announcement, AnnouncementAudienceType } from '@/api'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, Send, Users } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { api } from '@/api'
import { FormField as Field } from '@/components/common/form-field'
import { StatusBadge } from '@/components/common/status-badge'
import { formatSmartDateTime } from '@/components/common/time-format'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { announcementDeliveryStatusLabel, announcementDeliveryStatusTone } from './announcement-tone'

export function AnnouncementDeliverDialog({
  announcement,
  open,
  onOpenChange,
}: {
  announcement: Announcement | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [deliverInbox, setDeliverInbox] = useState(true)
  const [audienceType, setAudienceType] = useState<AnnouncementAudienceType>('all_users')
  const [userSearch, setUserSearch] = useState('')
  const [selectedUserIds, setSelectedUserIds] = useState<string[]>([])
  const [selectedChannelIds, setSelectedChannelIds] = useState<string[]>([])

  const handleOpenChange = (nextOpen: boolean) => {
    if (!nextOpen) {
      setDeliverInbox(true)
      setAudienceType('all_users')
      setUserSearch('')
      setSelectedUserIds([])
      setSelectedChannelIds([])
    }
    onOpenChange(nextOpen)
  }

  const usersQuery = useQuery({
    queryKey: ['users', 'announcement-deliver', userSearch],
    queryFn: () => api.listUsers({ page: 1, pageSize: 50, search: userSearch.trim() || undefined }),
    enabled: open && deliverInbox && audienceType === 'selected_users',
  })

  const channelsQuery = useQuery({
    queryKey: ['notification-channels', 'global', 'announcement-deliver'],
    queryFn: () => api.listNotificationChannels({ scope: 'global', page: 1, pageSize: 100 }),
    enabled: open,
  })

  const deliveriesQuery = useQuery({
    queryKey: ['announcements', announcement?.id, 'deliveries'],
    queryFn: () => api.listAnnouncementDeliveries(announcement!.id),
    enabled: open && Boolean(announcement?.id),
  })

  const enabledChannels = (channelsQuery.data?.items ?? []).filter(channel => channel.enabled)

  const deliverMutation = useMutation({
    mutationFn: () => api.deliverAnnouncement(announcement!.id, {
      deliverInbox,
      audienceType: deliverInbox ? audienceType : 'channels_only',
      userIds: deliverInbox && audienceType === 'selected_users' ? selectedUserIds : [],
      channelIds: selectedChannelIds,
    }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['announcements', announcement?.id, 'deliveries'] })
      toast.success(t('announcementsPage.deliverSuccess'))
    },
    onError: () => {
      toast.error(t('announcementsPage.deliverFailed'))
    },
  })

  const toggleId = (list: string[], id: string, setter: (next: string[]) => void) => {
    setter(list.includes(id) ? list.filter(item => item !== id) : [...list, id])
  }

  const canSubmit = Boolean(announcement)
    && (deliverInbox || selectedChannelIds.length > 0)
    && (!deliverInbox || audienceType !== 'selected_users' || selectedUserIds.length > 0)

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent className="max-h-[90dvh] max-w-xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('announcementsPage.deliverTitle')}</DialogTitle>
          <DialogDescription>
            {t('announcementsPage.deliverDescription', { title: announcement?.title ?? '' })}
          </DialogDescription>
        </DialogHeader>

        <div className="grid gap-4">
          <div className="grid gap-3 rounded-control border border-border p-3">
            <label className="flex cursor-pointer items-center justify-between gap-2 text-sm font-medium">
              <span className="inline-flex items-center gap-2">
                <Users aria-hidden="true" className="size-4 text-muted-foreground" />
                {t('announcementsPage.deliverInboxLabel')}
              </span>
              <Switch checked={deliverInbox} onCheckedChange={setDeliverInbox} />
            </label>

            {deliverInbox && (
              <div className="grid gap-3 pt-1">
                <Field label={t('announcementsPage.audienceLabel')}>
                  <Select value={audienceType} onValueChange={value => setAudienceType(value as AnnouncementAudienceType)}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="all_users">{t('announcementsPage.audienceAllUsers')}</SelectItem>
                      <SelectItem value="selected_users">{t('announcementsPage.audienceSelectedUsers')}</SelectItem>
                    </SelectContent>
                  </Select>
                </Field>

                {audienceType === 'selected_users' && (
                  <div className="grid gap-2">
                    <Input
                      placeholder={t('announcementsPage.searchUsersPlaceholder')}
                      value={userSearch}
                      onChange={event => setUserSearch(event.target.value)}
                    />
                    <div className="max-h-40 overflow-y-auto rounded-control border border-border p-2">
                      {(usersQuery.data?.items ?? []).length === 0
                        ? (
                            <p className="py-2 text-center text-xs text-muted-foreground">
                              {t('announcementsPage.noUsersFound')}
                            </p>
                          )
                        : (
                            <div className="grid gap-1.5">
                              {(usersQuery.data?.items ?? []).map(item => (
                                <label key={item.id} className="flex cursor-pointer items-center gap-2 rounded-sm px-1.5 py-1 text-xs hover:bg-muted/50">
                                  <Checkbox
                                    checked={selectedUserIds.includes(item.id)}
                                    onCheckedChange={() => toggleId(selectedUserIds, item.id, setSelectedUserIds)}
                                  />
                                  <span className="font-medium text-foreground">{item.name}</span>
                                  <span className="truncate text-muted-foreground">{item.email}</span>
                                </label>
                              ))}
                            </div>
                          )}
                    </div>
                    <p className="text-xs text-muted-foreground">
                      {t('announcementsPage.selectedUsersCount', { count: selectedUserIds.length })}
                    </p>
                  </div>
                )}
              </div>
            )}
          </div>

          <div className="grid gap-2.5 rounded-control border border-border p-3">
            <div className="flex items-center gap-2 text-sm font-medium">
              <Bell aria-hidden="true" className="size-4 text-muted-foreground" />
              <span>{t('announcementsPage.externalChannelsLabel')}</span>
            </div>
            {enabledChannels.length === 0
              ? (
                  <p className="text-xs text-muted-foreground">{t('announcementsPage.noExternalChannels')}</p>
                )
              : (
                  <div className="grid max-h-36 gap-1.5 overflow-y-auto">
                    {enabledChannels.map(channel => (
                      <label key={channel.id} className="flex cursor-pointer items-center justify-between gap-2 rounded-sm px-1.5 py-1 text-xs hover:bg-muted/50">
                        <span className="flex items-center gap-2">
                          <Checkbox
                            checked={selectedChannelIds.includes(channel.id)}
                            onCheckedChange={() => toggleId(selectedChannelIds, channel.id, setSelectedChannelIds)}
                          />
                          <span className="font-medium text-foreground">{channel.name}</span>
                        </span>
                        <span className="text-muted-foreground">{channel.adapterKind}</span>
                      </label>
                    ))}
                  </div>
                )}
          </div>

          {(deliveriesQuery.data?.items ?? []).length > 0 && (
            <div className="grid gap-2">
              <h4 className="text-xs font-medium text-muted-foreground">{t('announcementsPage.deliveryHistoryTitle')}</h4>
              <div className="grid max-h-40 gap-2 overflow-y-auto">
                {(deliveriesQuery.data?.items ?? []).map(record => (
                  <div key={record.id} className="flex flex-wrap items-center justify-between gap-2 rounded-control border border-border bg-muted/20 px-3 py-2 text-xs">
                    <div className="flex items-center gap-2">
                      <StatusBadge tone={announcementDeliveryStatusTone(record.status)}>
                        {announcementDeliveryStatusLabel(record.status, t)}
                      </StatusBadge>
                      <span className="text-muted-foreground">
                        {t('announcementsPage.deliveryRecordCounts', {
                          inboxDelivered: record.inboxDeliveredCount,
                          inboxTotal: record.inboxRecipientCount,
                          channelDelivered: record.channelDeliveredCount,
                          channelTotal: record.channelTotalCount,
                        })}
                      </span>
                    </div>
                    <span className="text-muted-foreground">{formatSmartDateTime(record.createdAt, t)}</span>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t('common.cancel')}
          </Button>
          <Button disabled={!canSubmit || deliverMutation.isPending} onClick={() => deliverMutation.mutate()}>
            <Send aria-hidden="true" className="mr-1.5 size-3.5" />
            {t('announcementsPage.deliverSubmit')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
