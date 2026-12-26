import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { useAbilities } from '../../hooks/useAbilities'
import { useBlockedUntil } from '../../hooks/useBlockedUntil'
import { formatDateTime } from '@/lib/formatDate'
import {
  domainVerdict,
  shouldPollDomain,
  VERDICT_TONE,
} from '../../lib/statusDomain'
import { useStatusPageSettings } from '../../queries/statusPage'
import {
  retryAtOf,
  useRecheckStatusDomain,
  useStatusDomain,
} from '../../queries/statusPageDomain'
import { StatusPill } from '../kit/StatusPill'
import { DomainChecks } from './DomainChecks'
import { DomainHostForm } from './DomainHostForm'
import { LoadError } from '../LoadError'

export function StatusDomainPanel() {
  const { t } = useTranslation('statusPage')
  const settings = useStatusPageSettings()
  const domain = useStatusDomain()
  const recheck = useRecheckStatusDomain()
  const { can } = useAbilities()
  const retryAt = retryAtOf(recheck.error)
  const limited = useBlockedUntil(retryAt)
  if (settings.isError && !settings.data) {
    return (
      <LoadError
        error={settings.error}
        onRetry={() => void settings.refetch()}
      />
    )
  }
  if (!settings.data) return <ListSkeleton rows={3} />
  const d = domain.data
  const verdict = d ? domainVerdict(d) : null
  return (
    <div className="space-y-4 pt-3">
      <DomainHostForm
        key={settings.data.custom_domain}
        settings={settings.data}
        isRoot={can('root')}
      />
      {domain.isError ? (
        <LoadError error={domain.error} onRetry={() => void domain.refetch()} />
      ) : null}
      {domain.isLoading ? <ListSkeleton rows={3} /> : null}
      {d && verdict && d.host ? (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <p role="status" className="inline-flex">
              <StatusPill
                tone={VERDICT_TONE[verdict]}
                label={t(`verdict.${verdict}`)}
                live={shouldPollDomain(d)}
              />
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="ml-auto"
              disabled={recheck.isPending || limited}
              onClick={() => {
                recheck.mutate()
              }}
            >
              {recheck.isPending ? t('domain.checking') : t('domain.recheck')}
            </Button>
          </div>
          {recheck.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {recheck.error.message}
              {limited
                ? ` ${t('domain.retryAt', { when: formatDateTime(new Date(retryAt).toISOString()) })}`
                : ''}
            </p>
          ) : null}
          <DomainChecks
            d={d}
            settings={settings.data}
            canWrite={can('write')}
            isRoot={can('root')}
          />
        </>
      ) : null}
    </div>
  )
}

// ref: 266d0faf9626
