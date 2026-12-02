import type { TFunction } from 'i18next'
import type { AnnouncementDelivery, AnnouncementStatus, AnnouncementTone } from '@/api'

export function announcementToneBadgeTone(tone: AnnouncementTone): 'info' | 'warning' | 'danger' | 'neutral' {
  switch (tone) {
    case 'danger':
      return 'danger'
    case 'warning':
      return 'warning'
    case 'promo':
      return 'info'
    default:
      return 'info'
  }
}

export function announcementToneLabel(tone: AnnouncementTone, t: TFunction) {
  switch (tone) {
    case 'danger':
      return t('announcementsPage.tones.danger')
    case 'warning':
      return t('announcementsPage.tones.warning')
    case 'promo':
      return t('announcementsPage.tones.promo')
    default:
      return t('announcementsPage.tones.info')
  }
}

export function announcementStatusBadgeTone(status: AnnouncementStatus): 'success' | 'warning' | 'neutral' {
  switch (status) {
    case 'published':
      return 'success'
    case 'draft':
      return 'warning'
    default:
      return 'neutral'
  }
}

export function announcementStatusLabel(status: AnnouncementStatus, t: TFunction) {
  switch (status) {
    case 'published':
      return t('announcementsPage.statuses.published')
    case 'draft':
      return t('announcementsPage.statuses.draft')
    default:
      return t('announcementsPage.statuses.archived')
  }
}

export function announcementDeliveryStatusTone(status: AnnouncementDelivery['status']): 'success' | 'warning' | 'danger' | 'info' {
  switch (status) {
    case 'succeeded':
      return 'success'
    case 'partial_failed':
      return 'warning'
    case 'failed':
      return 'danger'
    default:
      return 'info'
  }
}

export function announcementDeliveryStatusLabel(status: AnnouncementDelivery['status'], t: TFunction) {
  switch (status) {
    case 'succeeded':
      return t('announcementsPage.deliveryStatus.succeeded')
    case 'partial_failed':
      return t('announcementsPage.deliveryStatus.partialFailed')
    case 'failed':
      return t('announcementsPage.deliveryStatus.failed')
    case 'sending':
      return t('announcementsPage.deliveryStatus.sending')
    default:
      return t('announcementsPage.deliveryStatus.queued')
  }
}
