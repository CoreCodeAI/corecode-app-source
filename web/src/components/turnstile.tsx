/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toIntlLocale } from '@/i18n/languages'

declare global {
  interface Window {
    turnstile?: {
      render: (
        element: HTMLElement,
        options: Record<string, unknown>
      ) => unknown
      remove?: (widgetId: unknown) => void
    }
  }
}

const SCRIPT_ID = 'cf-turnstile'
// A failed load is tried again after each of these waits before the visitor is
// asked to act.
const LOAD_RETRY_DELAYS_MS = [1_000, 4_000]
// A blocked address can hang instead of failing. Mainland China loads the
// script within about 3 seconds.
const LOAD_SLOW_MS = 10_000

interface TurnstileProps {
  siteKey: string
  onVerify: (token: string) => void
  onExpire?: () => void
  onFailedChange?: (failed: boolean) => void
  // The form shows OAuth buttons above the check, which need no check.
  signInButtonsAbove?: boolean
  className?: string
}

function requestScript(): HTMLElement {
  const existing = document.querySelector<HTMLElement>(`#${SCRIPT_ID}`)
  if (existing) return existing
  const script = document.createElement('script')
  script.id = SCRIPT_ID
  script.src =
    'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
  script.async = true
  script.defer = true
  // A failed tag never loads again, so the next request needs a new one.
  script.addEventListener('error', () => script.remove())
  document.head.appendChild(script)
  return script
}

export function Turnstile(props: TurnstileProps) {
  const { siteKey, onVerify, onExpire, onFailedChange } = props
  const ref = useRef<HTMLDivElement | null>(null)
  const { t, i18n } = useTranslation()
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  // Turnstile's own default is the browser's language, not the console's.
  const language =
    toIntlLocale(i18n.resolvedLanguage || i18n.language)?.toLowerCase() ??
    'auto'

  // Callers pass inline callbacks. The widget reads them through a ref, so only
  // a new site key or language replaces it.
  const callbacks = useRef({ onVerify, onExpire, onFailedChange })
  useEffect(() => {
    callbacks.current = { onVerify, onExpire, onFailedChange }
  }, [onVerify, onExpire, onFailedChange])

  useEffect(() => {
    callbacks.current.onFailedChange?.(failed)
  }, [failed])

  useEffect(() => {
    let widgetId: unknown
    let script: HTMLElement | undefined
    let timer: number | undefined
    let loadRetries = 0
    let checkErrors = 0

    const render = () => {
      if (!ref.current || !window.turnstile) return
      try {
        widgetId = window.turnstile.render(ref.current, {
          sitekey: siteKey,
          language,
          callback: (token: string) => {
            checkErrors = 0
            setFailed(false)
            callbacks.current.onVerify(token)
          },
          // Turnstile tries again by itself after an error.
          'error-callback': () => {
            checkErrors += 1
            if (checkErrors > 1) setFailed(true)
          },
          'unsupported-callback': () => setFailed(true),
          'expired-callback': () => callbacks.current.onExpire?.(),
        })
      } catch {
        setFailed(true)
      }
    }
    const stopWaiting = () => {
      window.clearTimeout(timer)
      script?.removeEventListener('load', handleLoad)
      script?.removeEventListener('error', handleLoadError)
    }
    const load = () => {
      if (window.turnstile) {
        render()
        return
      }
      script = requestScript()
      script.addEventListener('load', handleLoad)
      script.addEventListener('error', handleLoadError)
      timer = window.setTimeout(() => setFailed(true), LOAD_SLOW_MS)
    }
    function handleLoad() {
      // A proxy or a blocker can answer with something that is not the script.
      if (!window.turnstile) {
        script?.remove()
        handleLoadError()
        return
      }
      stopWaiting()
      setFailed(false)
      render()
    }
    function handleLoadError() {
      stopWaiting()
      if (loadRetries === LOAD_RETRY_DELAYS_MS.length) {
        setFailed(true)
        return
      }
      timer = window.setTimeout(load, LOAD_RETRY_DELAYS_MS[loadRetries])
      loadRetries += 1
    }

    load()
    return () => {
      stopWaiting()
      if (widgetId) window.turnstile?.remove?.(widgetId)
    }
  }, [siteKey, language, attempt])

  const retry = () => {
    if (!window.turnstile) document.querySelector(`#${SCRIPT_ID}`)?.remove()
    setFailed(false)
    setAttempt((current) => current + 1)
  }

  return (
    <div className={props.className}>
      <div ref={ref} />
      {failed && (
        <Alert>
          <AlertDescription>
            <p>
              {t(
                'The human check could not load. Retry, switch networks or turn off ad blockers.'
              )}
            </p>
            {props.signInButtonsAbove && (
              <p>
                {t(
                  'Or use a sign-in button above, which needs no human check.'
                )}
              </p>
            )}
            <Button type='button' variant='outline' size='sm' onClick={retry}>
              {t('Retry')}
            </Button>
          </AlertDescription>
        </Alert>
      )}
    </div>
  )
}
