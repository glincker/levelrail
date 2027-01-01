import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { useAppNetwork } from '../../queries/appNetwork'
import { composeStackQueryOptions } from '../../queries/composeStack'
import { useUrlReachability } from '../overview/useUrlReachability'
import { TemplateDeployFixes } from './TemplateDeployFixes'
import { pollMs } from '../../lib/pollTier'
import type { ComposeStack, ComposeStackService } from '../../types/compose'
import { useDomainUrl } from '../overview/useAppUrl'

export interface TemplateDeployProgressProps {
  appId: string
  onNavigate: () => void
}

function failedService(stack: ComposeStack) {
  if (stack.phase !== 'failed' && stack.phase !== 'degraded') return undefined
  return stack.services.find((s) => !s.suspended && s.ready === 'False')
}

// A running container is not the same as an address that serves.
function ReadyLine({ service }: { service: ComposeStackService }) {
  const { t } = useTranslation(['templates', 'liftInstall'])
  const network = useAppNetwork(service.name).data
  const domain = service.domains?.[0]
  const toUrl = useDomainUrl(Boolean(domain))
  const url = domain ? toUrl(domain) : (network?.fallback_url ?? null)
  const { reach } = useUrlReachability(
    { name: service.name, suspended: service.suspended ?? false },
    url,
  )
  const answers = reach.state === 'reachable' || reach.state === 'local_only'
  // No address to check: the containers are all there is to report.
  if (network && url === null) {
    return <span className="text-foreground">{t('result.progress.ready')}</span>
  }
  if (!url || !answers) return <>{t('liftInstall:stillStarting')}</>
  return (
    <>
      <span className="text-foreground">{t('result.progress.ready')}</span>{' '}
      <a
        href={url}
        target="_blank"
        rel="noreferrer noopener"
        className={buttonVariants({ size: 'sm' })}
      >
        {t('liftInstall:open')}
      </a>
    </>
  )
}

/** One live line saying whether the deployed stack can be opened yet. */
export function TemplateDeployProgress({
  appId,
  onNavigate,
}: TemplateDeployProgressProps) {
  const { t } = useTranslation('templates')
  // Keeps polling on failure too: a restarting service can still recover.
  const { data } = useQuery({
    ...composeStackQueryOptions(appId),
    refetchInterval: pollMs('live'),
  })
  if (!data || data.phase === 'stopped') return null
  const failed = failedService(data)
  const active = data.services.filter((s) => !s.suspended)
  const web =
    active.find((s) => s.domains?.length) ?? active.find((s) => s.port)

  return (
    <div role="status" className="text-sm text-muted-foreground">
      {failed ? (
        <>
          <span className="text-destructive">
            {failed.reason
              ? t('result.progress.failedReason', {
                  service: failed.key,
                  reason: failed.reason,
                })
              : t('result.progress.failed', { service: failed.key })}
          </span>{' '}
          <Link
            to="/apps/$name/logs"
            params={{ name: failed.name }}
            className="font-medium text-foreground underline"
            onClick={onNavigate}
          >
            {t('result.progress.logs')}
          </Link>
          <TemplateDeployFixes name={failed.name} onNavigate={onNavigate} />
        </>
      ) : data.phase === 'running' && web ? (
        <ReadyLine service={web} />
      ) : data.phase === 'running' ? (
        <span className="text-foreground">{t('result.progress.ready')}</span>
      ) : (
        t('result.progress.starting', {
          ready: active.filter((s) => s.ready === 'True').length,
          total: active.length,
        })
      )}
    </div>
  )
}

// ref: e06b43839118
