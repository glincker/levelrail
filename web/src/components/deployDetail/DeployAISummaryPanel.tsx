import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon, SparklesGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  useDeployAISummary,
  useGenerateDeployAISummary,
} from '../../queries/deployAISummary'

/** DeployAISummaryPanel shows the AI cause and next step of a failed deploy; hidden while the feature is off. */
export function DeployAISummaryPanel({
  deployId,
  failed,
}: {
  deployId: string
  failed: boolean
}) {
  const { t } = useTranslation('deploySafety')
  const { data } = useDeployAISummary(deployId, failed)
  const generate = useGenerateDeployAISummary(deployId)

  if (!failed || !data || !data.enabled || !data.configured) return null
  const summary = data.summary
  if (!summary && data.state !== 'none') return null

  const action = (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={generate.isPending}
      onClick={() => generate.mutate()}
    >
      <RefreshCwGlassIcon className="size-4" aria-hidden="true" />
      {generate.isPending
        ? t('aiSummary.generating')
        : summary
          ? t('aiSummary.regenerate')
          : t('aiSummary.generate')}
    </Button>
  )

  return (
    <section aria-label={t('aiSummary.title')} className="space-y-2">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <SparklesGlassIcon
          className="size-5 shrink-0 text-muted-foreground"
          aria-hidden="true"
        />
        <h3 className="text-sm font-semibold text-foreground">
          {t('aiSummary.title')}
        </h3>
        <Badge variant="outline">{t('aiSummary.badge')}</Badge>
      </div>
      {summary?.status === 'ready' ? (
        <>
          <p className="text-sm text-muted-foreground">
            <span className="font-medium text-foreground">
              {t('aiSummary.cause')}
            </span>{' '}
            {summary.cause}
          </p>
          {summary.next_step ? (
            <p className="text-sm text-muted-foreground">
              <span className="font-medium text-foreground">
                {t('aiSummary.next')}
              </span>{' '}
              {summary.next_step}
            </p>
          ) : null}
          {summary.model ? (
            <p className="text-xs text-muted-foreground">
              {t('aiSummary.by', {
                provider: summary.provider ?? '',
                model: summary.model,
              })}
            </p>
          ) : null}
        </>
      ) : null}
      {summary?.status === 'failed' ? (
        <p className="text-sm text-muted-foreground">
          {t('aiSummary.failed', { error: summary.error ?? '' })}
        </p>
      ) : null}
      {!summary ? (
        <p className="text-sm text-muted-foreground">{t('aiSummary.none')}</p>
      ) : null}
      {generate.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('aiSummary.requestFailed')}
        </p>
      ) : null}
      <div>{action}</div>
    </section>
  )
}
