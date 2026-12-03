import { RefreshCw, TriangleAlert } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useTheme } from '@/app/theme-context'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

const TURNSTILE_SCRIPT_ID = 'cf-turnstile-api-script'
const TURNSTILE_SCRIPT_SRC = 'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'

interface TurnstileRenderOptions {
  'sitekey': string
  'action'?: string
  'theme'?: 'light' | 'dark' | 'auto'
  'language'?: string
  'size'?: 'normal' | 'flexible' | 'compact'
  'callback'?: (token: string) => void
  'expired-callback'?: () => void
  'error-callback'?: () => void
}

interface TurnstileApi {
  render: (container: HTMLElement, options: TurnstileRenderOptions) => string
  reset: (widgetId?: string) => void
  remove: (widgetId?: string) => void
}

declare global {
  interface Window {
    turnstile?: TurnstileApi
  }
}

let scriptLoadPromise: Promise<void> | null = null

function loadTurnstileScript(): Promise<void> {
  if (typeof window === 'undefined')
    return Promise.reject(new Error('window is unavailable'))
  if (window.turnstile)
    return Promise.resolve()
  if (scriptLoadPromise)
    return scriptLoadPromise

  scriptLoadPromise = new Promise<void>((resolve, reject) => {
    const failWithRemoval = (element: HTMLScriptElement, reason: string) => {
      element.remove()
      scriptLoadPromise = null
      reject(new Error(reason))
    }
    const handleLoad = (element: HTMLScriptElement) => {
      if (window.turnstile) {
        resolve()
        return
      }
      failWithRemoval(element, 'Cloudflare Turnstile API unavailable')
    }

    const existing = document.getElementById(TURNSTILE_SCRIPT_ID) as HTMLScriptElement | null
    if (existing) {
      if (window.turnstile) {
        resolve()
        return
      }
      existing.addEventListener('load', () => handleLoad(existing), { once: true })
      existing.addEventListener('error', () => failWithRemoval(existing, 'failed to load Cloudflare Turnstile script'), { once: true })
      return
    }

    const script = document.createElement('script')
    script.id = TURNSTILE_SCRIPT_ID
    script.src = TURNSTILE_SCRIPT_SRC
    script.async = true
    script.defer = true
    script.addEventListener('load', () => handleLoad(script), { once: true })
    script.addEventListener('error', () => failWithRemoval(script, 'failed to load Cloudflare Turnstile script'), { once: true })
    document.head.appendChild(script)
  })

  return scriptLoadPromise
}

function toTurnstileLanguage(language: string): string {
  const normalized = language.trim().toLowerCase()
  if (normalized === 'zh-cn' || normalized === 'zh-tw')
    return normalized
  if (normalized.startsWith('ja'))
    return 'ja'
  if (normalized.startsWith('ko'))
    return 'ko'
  return 'en'
}

export interface TurnstileWidgetProps {
  siteKey: string
  resetKey?: number
  onTokenChange: (token: string) => void
}

export function TurnstileWidget({ siteKey, resetKey = 0, onTokenChange }: TurnstileWidgetProps) {
  const { i18n, t } = useTranslation()
  const { mode } = useTheme()
  const containerRef = useRef<HTMLDivElement | null>(null)
  const widgetIdRef = useRef<string | null>(null)
  const onTokenChangeRef = useRef(onTokenChange)
  const [loadFailed, setLoadFailed] = useState(false)
  const [reloadNonce, setReloadNonce] = useState(0)

  useEffect(() => {
    onTokenChangeRef.current = onTokenChange
  }, [onTokenChange])

  const theme: 'light' | 'dark' | 'auto' = mode === 'system' ? 'auto' : mode
  const language = toTurnstileLanguage(i18n.language || 'zh-CN')

  useEffect(() => {
    let cancelled = false
    onTokenChangeRef.current('')

    loadTurnstileScript()
      .then(() => {
        if (cancelled || !containerRef.current || !window.turnstile)
          return
        setLoadFailed(false)
        widgetIdRef.current = window.turnstile.render(containerRef.current, {
          'sitekey': siteKey,
          'action': 'login',
          'theme': theme,
          'language': language,
          'size': 'flexible',
          'callback': token => onTokenChangeRef.current(token),
          'expired-callback': () => onTokenChangeRef.current(''),
          'error-callback': () => onTokenChangeRef.current(''),
        })
      })
      .catch(() => {
        if (!cancelled) {
          setLoadFailed(true)
          onTokenChangeRef.current('')
        }
      })

    return () => {
      cancelled = true
      if (widgetIdRef.current && window.turnstile) {
        try {
          window.turnstile.remove(widgetIdRef.current)
        }
        catch {
          // Ignore cleanup errors if the widget was already detached.
        }
        widgetIdRef.current = null
      }
    }
  }, [language, reloadNonce, siteKey, theme])

  useEffect(() => {
    if (resetKey === 0)
      return
    onTokenChangeRef.current('')
    if (widgetIdRef.current && window.turnstile) {
      try {
        window.turnstile.reset(widgetIdRef.current)
      }
      catch {
        // Ignore reset errors if widget is mid-unmount.
      }
    }
  }, [resetKey])

  if (loadFailed) {
    return (
      <Alert variant="destructive">
        <TriangleAlert />
        <AlertDescription className="grid gap-2">
          <span>{t('loginPage.captchaLoadFailed')}</span>
          <div>
            <Button
              size="sm"
              type="button"
              variant="outline"
              onClick={() => {
                scriptLoadPromise = null
                setLoadFailed(false)
                setReloadNonce(prev => prev + 1)
              }}
            >
              <RefreshCw size={14} />
              {t('loginPage.captchaRetry')}
            </Button>
          </div>
        </AlertDescription>
      </Alert>
    )
  }

  return <div ref={containerRef} className="min-h-[65px] w-full" data-testid="turnstile-widget" />
}
