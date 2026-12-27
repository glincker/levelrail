import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { useTrafficSummary } from '../../queries/trafficSummary'

export function TrafficProblemsBanner({
  onShowNotResolving,
}: Readonly<{ onShowNotResolving: () => void }>) {
  const { t } = useTranslation('domainReach')
  const { data } = useTrafficSummary()
  const unresolved = data?.domains_not_resolving ?? 0
  const zones = data?.zones_not_delegated ?? 0
  if (unresolved <= 0 && zones <= 0) return null
  // The server omits a count it could not work out, so say that instead of 0.
  const zonesUnknown = data?.unavailable?.includes('zones_not_delegated')
  return (
    <Alert role="status">
      <AlertDescription className="flex flex-wrap items-center gap-x-4 gap-y-2">
        {unresolved > 0 ? (
          <span className="flex items-center gap-2">
            {t('problems.notResolving', { count: unresolved })}
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={onShowNotResolving}
            >
              {t('problems.show')}
            </Button>
          </span>
        ) : null}
        {zones > 0 ? (
          <span className="flex items-center gap-2">
            {t('problems.zones', { count: zones })}
            <Link
              to="/dns"
              className={buttonVariants({ size: 'sm', variant: 'outline' })}
            >
              {t('problems.openDns')}
            </Link>
          </span>
        ) : null}
        {zonesUnknown ? <span>{t('problems.zonesUnknown')}</span> : null}
      </AlertDescription>
    </Alert>
  )
}

// ref: 6febe4bd1f75
