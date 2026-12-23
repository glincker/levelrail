import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { CREDENTIAL_TEST_TIMEOUT_MS } from '@/queries/providerCatalog'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  classifyFailure,
  identityOf,
  type TestOutcome,
} from './credentialChecks'
import { CapabilityMatrix } from './CapabilityMatrix'
import { parseCapabilities } from './capabilityParse'

// Result of a credential test: spinner, verified identity, or one typed fix hint.
const SLOW_AFTER_S = 6

// Honest activity line: what is being contacted, real elapsed seconds, and when it will give up.
function TestProgress({ name }: { name: string }) {
  const { t } = useTranslation('extensions')
  const [elapsed, setElapsed] = useState(0)
  useEffect(() => {
    const id = setInterval(() => setElapsed((n) => n + 1), 1000)
    return () => clearInterval(id)
  }, [])
  const slow = elapsed >= SLOW_AFTER_S
  return (
    <div className="flex min-h-5 items-center gap-2 text-sm text-muted-foreground">
      <LevelrailLoader size="inline" decorative />
      <span role="status" aria-live="polite" className="min-w-0 break-words">
        {slow
          ? t('cred.stillWaiting', {
              name,
              seconds: Math.round(CREDENTIAL_TEST_TIMEOUT_MS / 1000),
            })
          : t('cred.contacting', { name })}
      </span>
      <span aria-live="off" className="ml-auto text-xs tabular-nums">
        {t('cred.seconds', { n: elapsed })}
      </span>
    </div>
  )
}

export function CredentialTestPanel({
  pending,
  outcome,
  errorMessage,
  providerName,
  onRetry,
  onRecheck,
}: {
  pending: boolean
  outcome: TestOutcome | null
  errorMessage: string
  providerName: string
  onRetry?: () => void
  onRecheck?: () => void
}) {
  const { t } = useTranslation('extensions')
  if (pending) return <TestProgress name={providerName} />
  if (errorMessage)
    return (
      <div role="alert" className="min-h-5 space-y-1 text-sm">
        <p className="flex items-start gap-1.5 text-tone-danger">
          <TriangleAlertGlassIcon
            aria-hidden="true"
            className="mt-0.5 size-4 shrink-0"
          />
          <span className="min-w-0 break-words">{errorMessage}</span>
        </p>
        {errorMessage.startsWith('unknown credential field') ? (
          <p className="pl-5.5 text-xs text-muted-foreground">
            {t('cred.unknownField')}
          </p>
        ) : null}
        {onRetry ? (
          <Button type="button" size="sm" variant="outline" onClick={onRetry}>
            {t('cred.retry')}
          </Button>
        ) : null}
      </div>
    )
  if (!outcome) return null
  if (outcome.ok) {
    const who = identityOf(outcome.message)
    const caps = parseCapabilities(outcome.capabilities)
    return (
      <div className="space-y-2">
        <p
          role="status"
          className="flex items-start gap-1.5 text-sm text-tone-success"
        >
          <CircleCheckGlassIcon
            aria-hidden="true"
            className="mt-0.5 size-4 shrink-0"
          />
          <span className="min-w-0 break-words">
            <span className="font-medium">{t('cred.verified')}</span>
            {who ? ` ${t('cred.connectedAs', { who })}` : ''}
          </span>
        </p>
        <CapabilityMatrix
          capabilities={caps}
          onRecheck={onRecheck}
          rechecking={false}
        />
      </div>
    )
  }
  const kind = classifyFailure(outcome)
  return (
    <div role="alert" className="space-y-1 text-sm">
      <p className="flex items-start gap-1.5 text-tone-danger">
        <TriangleAlertGlassIcon
          aria-hidden="true"
          className="mt-0.5 size-4 shrink-0"
        />
        <span className="min-w-0 break-words">{outcome.message}</span>
      </p>
      {kind !== 'other' ? (
        <p className="pl-5.5 text-xs text-muted-foreground">
          {t(`cred.fix.${kind}`, { action: outcome.needs ?? '' })}
        </p>
      ) : null}
    </div>
  )
}

// ref: 1cdb77c7c1ab
