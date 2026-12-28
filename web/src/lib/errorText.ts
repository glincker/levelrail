import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { ApiError } from './apiError'
import { translateShared } from './activeLocale'
import {
  CODE_KIND,
  KEEP_SERVER_TEXT,
  PLAIN_CODES,
  RETRYABLE,
  RUNNABLE_FIX_IDS,
  STATUS_KIND,
  abilityFromMessage,
  isSafeServerText,
  isTimeoutError,
  kindFromMessage,
  type ErrorKind,
} from './errorCatalog'

export interface ErrorText {
  title?: string
  message: string
  action?: string
  // Safe server text shown after the plain explanation when it adds detail.
  raw?: string
}

type Translate = (key: string, defaultValue: string) => string

function kindOf(err: unknown, raw: string): ErrorKind | undefined {
  if (err instanceof ApiError) {
    if (err.code && PLAIN_CODES.has(err.code)) return undefined
    if (err.status === 403 && abilityFromMessage(raw)) return 'missingAbility'
    const byCode = err.code ? CODE_KIND[err.code] : undefined
    // A generic status code must not hide a more specific status mapping.
    return (
      byCode ??
      kindFromMessage(raw) ??
      STATUS_KIND[err.status] ??
      (err.status >= 500 ? 'serverError' : undefined)
    )
  }
  if (isTimeoutError(err)) return 'timeout'
  if (err instanceof TypeError) return 'network'
  return kindFromMessage(raw)
}

// The server's next step for one exact message, translated when we have it.
function hintOf(err: unknown, tr: Translate) {
  const fix = err instanceof ApiError ? err.fix : undefined
  if (!fix || RUNNABLE_FIX_IDS.has(fix.id)) return {}
  return {
    translated: tr(`apiError.nextStep.${fix.id}`, '') || undefined,
    label: fix.label,
  }
}

function build(err: unknown, tr: Translate): ErrorText {
  const raw = err instanceof Error ? err.message.trim() : ''
  const kind = kindOf(err, raw)
  const safe = isSafeServerText(raw)
  const generic = tr('apiError.generic', 'The server hit an error. Try again.')
  const retry = tr(
    'apiError.friendly.generic.action',
    'Try again, and quote the request ID if it keeps failing.',
  )
  const hint = hintOf(err, tr)
  if (!kind) {
    return {
      message: safe ? raw : generic,
      action: hint.translated ?? hint.label ?? (safe ? undefined : retry),
    }
  }
  const base = `apiError.friendly.${kind}`
  const ability =
    kind === 'missingAbility' ? abilityFromMessage(raw) : undefined
  const fill = (text: string) =>
    ability ? text.replace('{{ability}}', ability) : text
  const keepServer = KEEP_SERVER_TEXT.has(kind) && safe
  const title = tr(`${base}.title`, '') || undefined
  const message = keepServer
    ? raw
    : fill(tr(`${base}.message`, safe ? raw : generic))
  return {
    title,
    message,
    raw: safe && raw !== message ? raw : undefined,
    action:
      hint.translated ||
      fill(tr(`${base}.action`, '')) ||
      hint.label ||
      (RETRYABLE.has(kind) ? retry : undefined),
  }
}

// Translates any request failure into one sentence plus an optional next step.
export function errorText(err: unknown): ErrorText {
  return build(err, translateShared)
}

export function useErrorText(): (err: unknown) => ErrorText {
  const { t } = useTranslation('common')
  return useCallback(
    (err: unknown) =>
      build(err, (key, defaultValue) => t(key, { defaultValue })),
    [t],
  )
}
