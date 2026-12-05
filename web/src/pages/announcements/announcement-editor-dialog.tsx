import type { Announcement, AnnouncementPayload } from '@/api'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'
import { api } from '@/api'
import { FormField as Field } from '@/components/common/form-field'
import { MarkdownEditor } from '@/components/common/markdown-editor'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'

const announcementFormSchema = z.object({
  title: z.string().trim().min(1).max(160),
  summary: z.string().max(400),
  contentMarkdown: z.string(),
  tone: z.enum(['info', 'warning', 'danger', 'promo']),
  status: z.enum(['draft', 'published', 'archived']),
  pinned: z.boolean(),
  bannerEnabled: z.boolean(),
  bannerText: z.string().max(240),
  bannerDismissible: z.boolean(),
  bannerLinkUrl: z.string().trim().refine(
    value => value === '' || (value.startsWith('/') && !value.startsWith('//')) || value.startsWith('https://'),
    { message: 'invalid_banner_link' },
  ),
  startsAt: z.string(),
  endsAt: z.string(),
})

type AnnouncementFormValues = z.infer<typeof announcementFormSchema>

function toDatetimeLocalValue(iso: string | null | undefined) {
  if (!iso)
    return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime()))
    return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function fromDatetimeLocalValue(local: string) {
  const trimmed = local.trim()
  if (!trimmed)
    return null
  const date = new Date(trimmed)
  if (Number.isNaN(date.getTime()))
    return null
  return date.toISOString()
}

function defaultsFromAnnouncement(announcement: Announcement | null): AnnouncementFormValues {
  return {
    title: announcement?.title ?? '',
    summary: announcement?.summary ?? '',
    contentMarkdown: announcement?.contentMarkdown ?? '',
    tone: announcement?.tone ?? 'info',
    status: announcement?.status ?? 'published',
    pinned: announcement?.pinned ?? false,
    bannerEnabled: announcement?.bannerEnabled ?? false,
    bannerText: announcement?.bannerText ?? '',
    bannerDismissible: announcement?.bannerDismissible ?? true,
    bannerLinkUrl: announcement?.bannerLinkUrl ?? '',
    startsAt: toDatetimeLocalValue(announcement?.startsAt),
    endsAt: toDatetimeLocalValue(announcement?.endsAt),
  }
}

export function AnnouncementEditorDialog({
  announcement,
  open,
  onOpenChange,
  onSaved,
}: {
  announcement: Announcement | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved?: (saved: Announcement) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const form = useForm<AnnouncementFormValues>({
    resolver: zodResolver(announcementFormSchema),
    defaultValues: defaultsFromAnnouncement(announcement),
  })

  useEffect(() => {
    if (open)
      form.reset(defaultsFromAnnouncement(announcement))
  }, [announcement, form, open])

  const bannerEnabled = form.watch('bannerEnabled')

  const saveMutation = useMutation({
    mutationFn: async (values: AnnouncementFormValues) => {
      const startsAt = fromDatetimeLocalValue(values.startsAt)
      const endsAt = fromDatetimeLocalValue(values.endsAt)
      const payload: AnnouncementPayload = {
        title: values.title.trim(),
        summary: values.summary.trim(),
        contentMarkdown: values.contentMarkdown,
        tone: values.tone,
        status: values.status,
        pinned: values.pinned,
        bannerEnabled: values.bannerEnabled,
        bannerText: values.bannerText.trim(),
        bannerDismissible: values.bannerDismissible,
        bannerLinkUrl: values.bannerLinkUrl.trim(),
        startsAt,
        endsAt,
        ...(announcement && !startsAt ? { clearStartsAt: true } : {}),
        ...(announcement && !endsAt ? { clearEndsAt: true } : {}),
      }
      return announcement
        ? api.updateAnnouncement(announcement.id, payload)
        : api.createAnnouncement(payload)
    },
    onSuccess: (saved) => {
      void queryClient.invalidateQueries({ queryKey: ['announcements'] })
      toast.success(announcement ? t('announcementsPage.updatedToast') : t('announcementsPage.createdToast'))
      onOpenChange(false)
      onSaved?.(saved)
    },
    onError: () => {
      toast.error(t('announcementsPage.saveFailed'))
    },
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>
            {announcement ? t('announcementsPage.editTitle') : t('announcementsPage.createTitle')}
          </DialogTitle>
          <DialogDescription>
            {t('announcementsPage.editorDescription')}
          </DialogDescription>
        </DialogHeader>

        <form className="grid gap-4" onSubmit={form.handleSubmit(values => saveMutation.mutate(values))}>
          <Field
            error={form.formState.errors.title ? t('announcementsPage.titleRequired') : undefined}
            label={t('announcementsPage.titleLabel')}
          >
            <Input
              placeholder={t('announcementsPage.titlePlaceholder')}
              {...form.register('title')}
            />
          </Field>

          <Field label={t('announcementsPage.summaryLabel')}>
            <Input
              placeholder={t('announcementsPage.summaryPlaceholder')}
              {...form.register('summary')}
            />
          </Field>

          <div className="grid gap-3 sm:grid-cols-3">
            <Field label={t('announcementsPage.toneLabel')}>
              <Controller
                control={form.control}
                name="tone"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="info">{t('announcementsPage.tones.info')}</SelectItem>
                      <SelectItem value="warning">{t('announcementsPage.tones.warning')}</SelectItem>
                      <SelectItem value="danger">{t('announcementsPage.tones.danger')}</SelectItem>
                      <SelectItem value="promo">{t('announcementsPage.tones.promo')}</SelectItem>
                    </SelectContent>
                  </Select>
                )}
              />
            </Field>

            <Field label={t('announcementsPage.statusLabel')}>
              <Controller
                control={form.control}
                name="status"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="draft">{t('announcementsPage.statuses.draft')}</SelectItem>
                      <SelectItem value="published">{t('announcementsPage.statuses.published')}</SelectItem>
                      <SelectItem value="archived">{t('announcementsPage.statuses.archived')}</SelectItem>
                    </SelectContent>
                  </Select>
                )}
              />
            </Field>

            <div className="flex items-end pb-1.5">
              <label className="flex cursor-pointer items-center gap-2 text-sm">
                <Controller
                  control={form.control}
                  name="pinned"
                  render={({ field }) => (
                    <Switch checked={field.value} onCheckedChange={field.onChange} />
                  )}
                />
                <span>{t('announcementsPage.pinnedLabel')}</span>
              </label>
            </div>
          </div>

          <Field label={t('announcementsPage.contentLabel')}>
            {fieldControl => (
              <Controller
                control={form.control}
                name="contentMarkdown"
                render={({ field }) => (
                  <MarkdownEditor
                    key={open ? (announcement?.id ?? 'create') : 'closed'}
                    allowImages
                    placeholder={t('announcementsPage.contentPlaceholder')}
                    previewEmptyText={t('announcementsPage.previewEmpty')}
                    previewLabel={t('announcementsPage.previewTab')}
                    textareaProps={fieldControl}
                    value={field.value}
                    writeLabel={t('announcementsPage.writeTab')}
                    onBlur={field.onBlur}
                    onChange={field.onChange}
                  />
                )}
              />
            )}
          </Field>

          <div className="grid gap-3 rounded-control border border-border bg-muted/20 p-3">
            <label className="flex cursor-pointer items-center justify-between gap-2 text-sm font-medium">
              <span>{t('announcementsPage.bannerEnabledLabel')}</span>
              <Controller
                control={form.control}
                name="bannerEnabled"
                render={({ field }) => (
                  <Switch checked={field.value} onCheckedChange={field.onChange} />
                )}
              />
            </label>

            {bannerEnabled && (
              <div className="grid gap-3 pt-1">
                <Field label={t('announcementsPage.bannerTextLabel')}>
                  <Input
                    placeholder={t('announcementsPage.bannerTextPlaceholder')}
                    {...form.register('bannerText')}
                  />
                </Field>
                <Field
                  error={form.formState.errors.bannerLinkUrl ? t('announcementsPage.bannerLinkInvalid') : undefined}
                  label={t('announcementsPage.bannerLinkLabel')}
                >
                  <Input
                    placeholder={t('announcementsPage.bannerLinkPlaceholder')}
                    {...form.register('bannerLinkUrl')}
                  />
                </Field>
                <label className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
                  <Controller
                    control={form.control}
                    name="bannerDismissible"
                    render={({ field }) => (
                      <Switch checked={field.value} onCheckedChange={field.onChange} />
                    )}
                  />
                  <span>{t('announcementsPage.bannerDismissibleLabel')}</span>
                </label>
              </div>
            )}
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('announcementsPage.startsAtLabel')}>
              <Input type="datetime-local" {...form.register('startsAt')} />
            </Field>
            <Field label={t('announcementsPage.endsAtLabel')}>
              <Input type="datetime-local" {...form.register('endsAt')} />
            </Field>
          </div>

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t('common.cancel')}
            </Button>
            <Button disabled={saveMutation.isPending} type="submit">
              {t('common.save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
