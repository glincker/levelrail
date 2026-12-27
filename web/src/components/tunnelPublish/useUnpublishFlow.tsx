import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import {
  useUnpublishTunnel,
  type PublishChange,
  type PublishedHost,
} from '../../queries/tunnelPublish'
import { publishErrorMessage } from './publishError'

/** Preview, confirm and step-up for removing one tunnel address. */
export function useUnpublishFlow() {
  const { t } = useTranslation('tunnelPublish')
  const { t: tHub } = useTranslation('cloudflareHub')
  const unpublish = useUnpublishTunnel()
  const [target, setTarget] = useState<PublishedHost | null>(null)
  const [changes, setChanges] = useState<PublishChange[]>([])
  const [error, setError] = useState('')
  const fail = (e: unknown) => setError(publishErrorMessage(e, t, tHub))
  const stepUp = useHubStepUp('cloudflare', fail)

  const ask = (host: PublishedHost) => {
    setTarget(host)
    setChanges([])
    setError('')
    unpublish.mutate(
      { app_id: host.app_id, hostname: host.hostname, dry_run: true },
      { onSuccess: (r) => setChanges(r.changes), onError: fail },
    )
  }
  const confirm = () => {
    if (!target) return
    setError('')
    void stepUp.run(async () => {
      await unpublish.mutateAsync({
        app_id: target.app_id,
        hostname: target.hostname,
        dry_run: false,
      })
      setTarget(null)
    })
  }

  const dialog = (
    <>
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(next) => {
          if (!next) setTarget(null)
        }}
        title={t('unpublish.title', { host: target?.hostname ?? '' })}
        description={t('unpublish.description')}
        consequences={changes.map(
          (c) => `${t(`action.${c.action}`)}: ${t(`change.${c.id}`)}`,
        )}
        confirmLabel={t('unpublish.action')}
        cancelLabel={t('cancel')}
        tone="destructive"
        pending={unpublish.isPending}
        confirmDisabled={changes.length === 0}
        error={error || null}
        onConfirm={confirm}
      />
      {stepUp.dialog}
    </>
  )
  return { ask, dialog }
}

// ref: c5bb6f9e7867
