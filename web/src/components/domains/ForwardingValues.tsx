import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import { Skeleton } from '@/components/ui/skeleton'
import { PLATFORM_ANCHORS } from '../../lib/platformSettingsIndex'
import {
  forwardingQueryOptions,
  useReachCheck,
} from '../../queries/domainReach'

function OutsideCheck() {
  const { t } = useTranslation('liftReach')
  const check = useReachCheck()
  const result = check.data
  const failure = check.error?.message ?? result?.error
  return (
    <div className="space-y-2" aria-live="polite">
      <Button
        type="button"
        size="sm"
        disabled={check.isPending}
        onClick={() => {
          check.mutate()
        }}
      >
        {check.isPending ? t('check.checking') : t('check.check')}
      </Button>
      {result && !result.configured ? (
        <p className="text-sm text-muted-foreground">
          {t('check.notConfigured')}
        </p>
      ) : null}
      {result?.configured ? (
        <ul className="flex flex-wrap gap-2">
          {result.ports.map((p) => (
            <li key={p.port}>
              <Badge
                variant={
                  p.result === 'reachable'
                    ? 'success'
                    : p.result === 'unreachable'
                      ? 'warning'
                      : 'outline'
                }
              >
                {t('check.port', { port: p.port })}:{' '}
                {p.result === 'reachable'
                  ? t('check.reachable')
                  : p.result === 'unreachable'
                    ? t('check.unreachable')
                    : t('check.unknown')}
              </Badge>
            </li>
          ))}
        </ul>
      ) : null}
      {failure ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('check.failed', { error: failure })}
        </p>
      ) : null}
    </div>
  )
}

/**
 * ForwardingValues walks through the router setup around each rule's values.
 * withCheck is off for hosts that already carry their own outside check button.
 */
export function ForwardingValues({
  withCheck = true,
}: {
  withCheck?: boolean
}) {
  const { t } = useTranslation('domainReach')
  const { t: tLift } = useTranslation('liftReach')
  const { data, isLoading, error, refetch } = useQuery(forwardingQueryOptions())
  if (isLoading) return <Skeleton className="h-20 w-full" />
  if (error || !data) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  return (
    <div className="space-y-3">
      <ol className="list-decimal space-y-2 pl-5 text-sm">
        <li>{tLift('steps.open')}</li>
        <li>{tLift('steps.find')}</li>
        <li className="space-y-2">
          <p>{tLift('steps.add')}</p>
          <ul aria-label={t('forward.title')} className="space-y-1">
            {data.rows.map((r) => {
              const target = `${r.internal_address ?? '?'}:${r.internal_port}`
              const label = `${r.protocol} ${r.external_port} -> ${target}`
              return (
                <li
                  key={r.name}
                  className="flex items-center gap-3 rounded-md bg-muted/40 px-3 py-2 font-mono text-sm"
                >
                  <span className="w-10 font-semibold">{r.external_port}</span>
                  <ArrowRightGlassIcon
                    className="size-5 text-muted-foreground"
                    aria-hidden="true"
                  />
                  <span className="min-w-0 flex-1 break-all">{target}</span>
                  <CopyButton
                    value={target}
                    variant="ghost"
                    aria-label={t('forward.copy', { value: label })}
                  />
                </li>
              )
            })}
          </ul>
        </li>
        <li>{tLift('steps.save')}</li>
      </ol>
      {withCheck ? <OutsideCheck /> : null}
      <Link
        to="/settings/platform/ingress"
        hash={PLATFORM_ANCHORS.ddns}
        className="inline-block text-sm font-medium underline underline-offset-4 hover:text-primary"
      >
        {tLift('check.ddns')}
      </Link>
    </div>
  )
}

// ref: c044778651d8
