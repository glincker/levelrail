import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { composeStackQueryOptions } from '../../queries/composeStack'
import { pollMs } from '../../lib/pollTier'
import type { ComposeStack } from '../../types/compose'

export interface TemplateDeployProgressProps {
  appId: string
  onNavigate: () => void
}

function failedService(stack: ComposeStack) {
  if (stack.phase !== 'failed' && stack.phase !== 'degraded') return undefined
  return stack.services.find((s) => !s.suspended && s.ready === 'False')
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

  return (
    <p role="status" className="text-sm text-muted-foreground">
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
        </>
      ) : data.phase === 'running' ? (
        <span className="text-foreground">{t('result.progress.ready')}</span>
      ) : (
        t('result.progress.starting', {
          ready: active.filter((s) => s.ready === 'True').length,
          total: active.length,
        })
      )}
    </p>
  )
}

// ref: e06b43839118
