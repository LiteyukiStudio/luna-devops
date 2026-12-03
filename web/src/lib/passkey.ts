import type { TFunction } from 'i18next'
import { browserSupportsWebAuthn } from '@simplewebauthn/browser'
import { ApiError } from '@/api'

function isIPLiteralHost(hostname: string) {
  const host = hostname.trim().replace(/^\[|\]$/g, '')
  if (!host)
    return true
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(host))
    return true
  return host.includes(':')
}

export function isPasskeyOriginSupported() {
  if (typeof window === 'undefined' || !browserSupportsWebAuthn() || !window.isSecureContext)
    return false
  return !isIPLiteralHost(window.location.hostname)
}

export function suggestPasskeyDeviceName() {
  if (typeof navigator === 'undefined')
    return ''
  const ua = navigator.userAgent || ''
  let os = ''
  if (/iPhone/i.test(ua))
    os = 'iPhone'
  else if (/iPad/i.test(ua))
    os = 'iPad'
  else if (/Macintosh|Mac OS X/i.test(ua))
    os = 'Mac'
  else if (/Windows/i.test(ua))
    os = 'Windows'
  else if (/Android/i.test(ua))
    os = 'Android'
  else if (/Linux/i.test(ua))
    os = 'Linux'

  let browser = ''
  if (/Edg\//i.test(ua))
    browser = 'Edge'
  else if (/Chrome\//i.test(ua) && !/Edg\//i.test(ua))
    browser = 'Chrome'
  else if (/Firefox\//i.test(ua))
    browser = 'Firefox'
  else if (/Safari\//i.test(ua) && !/Chrome\//i.test(ua))
    browser = 'Safari'

  return [os, browser].filter(Boolean).join(' · ')
}

export function isPasskeyUserCancelledError(error: unknown) {
  return error instanceof Error && error.name === 'NotAllowedError'
}

export function resolvePasskeyErrorMessage(error: unknown, t: TFunction, fallbackMessage: string) {
  if (error instanceof ApiError)
    return error.message
  if (error instanceof Error) {
    switch (error.name) {
      case 'InvalidStateError':
        return t('errors.auth.passkey.already_registered')
      case 'SecurityError':
        return t('errors.auth.passkey.origin_invalid')
      case 'ConstraintError':
      case 'NotSupportedError':
        return t('errors.auth.passkey.unsupported')
      default:
        return fallbackMessage
    }
  }
  return fallbackMessage
}
