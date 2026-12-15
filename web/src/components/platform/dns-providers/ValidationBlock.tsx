import { formatDateTime } from '@/lib/formatDate'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import type {
  DnsValidation,
  DnsValidationOutcome,
} from '@/queries/dnsProviderHelp'

const OUTCOME_KEYS = {
  ok: 'validation.outcome.ok',
  invalid: 'validation.outcome.invalid',
  denied: 'validation.outcome.denied',
  unreachable: 'validation.outcome.unreachable',
  ip_blocked: 'validation.outcome.ip_blocked',
  not_eligible: 'validation.outcome.not_eligible',
  rate_limited: 'validation.outcome.rate_limited',
  error: 'validation.outcome.error',
} as const satisfies Record<DnsValidationOutcome, string>

/** Typed result of a credential test: outcome, missing scopes, zones, hint and expiry. */
export function ValidationBlock({ v }: Readonly<{ v: DnsValidation }>) {
  const { t } = useTranslation('dnsProviders')
  // Captured once so the expiry hint does not flicker between renders.
  const [now] = useState(() => Date.now())
  const missing = v.missing_scopes ?? []
  const expires = v.expires_at ? Date.parse(v.expires_at) : null
  return (
    <section
      aria-label={t('validation.title')}
      className="grid gap-2 rounded-lg bg-muted/40 p-3 text-sm"
    >
      <p className="flex flex-wrap items-center gap-2">
        <Badge variant={v.ok ? 'success' : 'destructive'}>
          {t(OUTCOME_KEYS[v.outcome] ?? OUTCOME_KEYS.error)}
        </Badge>
        <span className="text-xs text-muted-foreground">
          {t('validation.zones', { count: v.zones_visible })}
        </span>
        {v.ok ? (
          <Badge variant={v.write_proven ? 'success' : 'muted'}>
            {v.write_proven
              ? t('validation.writeProven')
              : t('validation.readOnly')}
          </Badge>
        ) : null}
        {v.retryable ? (
          <span className="text-xs text-muted-foreground">
            {t('validation.retryable')}
          </span>
        ) : null}
      </p>
      {missing.length > 0 ? (
        <ul
          aria-label={t('validation.missing')}
          className="flex flex-wrap items-center gap-1.5"
        >
          {missing.map((s) => (
            <li key={s}>
              <Badge variant="warning">
                <code className="font-mono">{s}</code>
              </Badge>
            </li>
          ))}
        </ul>
      ) : null}
      {v.fix_hint ? <p className="text-xs">{v.fix_hint}</p> : null}
      {expires !== null && !Number.isNaN(expires) ? (
        <p className="text-xs text-muted-foreground">
          {expires <= now ? t('validation.expired') : t('validation.expires')}:{' '}
          {formatDateTime(expires)}
        </p>
      ) : null}
    </section>
  )
}

// ref: e4be7557b972
