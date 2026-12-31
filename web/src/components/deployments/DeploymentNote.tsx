import { Trans, useTranslation } from 'react-i18next'
import { RelativeTime } from '@/components/kit'
import type { Deployment } from '../../types/deployment'
import { deployInterruption } from '../../lib/deployInterruption'
import { shortId } from '../../lib/deploymentPresentation'

function DeployRefLink({
  id,
  onOpen,
}: {
  id: string
  onOpen: (id: string) => void
}) {
  return (
    <button
      type="button"
      onClick={() => {
        onOpen(id)
      }}
      className="rounded-sm font-mono underline underline-offset-4 outline-none hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60"
    >
      {shortId(id)}
    </button>
  )
}

/** Explains a queued, canceled or superseded deploy, with links to the deploys involved. */
export function DeploymentNote({
  d,
  onOpen,
}: {
  d: Deployment
  onOpen: (id: string) => void
}) {
  const { t } = useTranslation('deploys')
  const kind = deployInterruption(d.reason)
  if (kind) {
    return (
      <span className="text-sm text-muted-foreground">
        {t(`interruption.${kind}`)}. {t('interruption.retry')}.
      </span>
    )
  }
  if (d.status === 'queued') {
    return (
      <span className="text-xs text-muted-foreground">
        {d.queue_position !== null
          ? t('deploymentNote.queuedAt', { place: d.queue_position })
          : t('deploymentNote.queued')}
        {d.wait_reason ? `, ${d.wait_reason}` : ''}
        {d.blocked_by && (
          <>
            {' '}
            <Trans
              t={t}
              i18nKey="deploymentNote.blockedBy"
              components={{
                ref: <DeployRefLink id={d.blocked_by} onOpen={onOpen} />,
              }}
            />
          </>
        )}
      </span>
    )
  }
  if (d.status === 'canceled') {
    return (
      <span className="text-sm text-muted-foreground">
        {d.canceled_by
          ? t('deploymentNote.canceledBy', { name: d.canceled_by })
          : t('deploymentNote.canceled')}
        {d.finished_at && (
          <>
            {', '}
            <RelativeTime at={d.finished_at} />
          </>
        )}
        {d.superseded_by && (
          <>
            {'. '}
            <Trans
              t={t}
              i18nKey="deploymentNote.replacedBy"
              components={{
                ref: <DeployRefLink id={d.superseded_by} onOpen={onOpen} />,
              }}
            />
          </>
        )}
        .
      </span>
    )
  }
  if (d.superseded_by) {
    return (
      <span className="text-sm text-muted-foreground">
        <Trans
          t={t}
          i18nKey="deploymentNote.supersededBy"
          components={{
            ref: <DeployRefLink id={d.superseded_by} onOpen={onOpen} />,
          }}
        />
      </span>
    )
  }
  return null
}
