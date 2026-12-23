import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  isConnectorInUse,
  useRunTunnelHere,
} from '../../../queries/cloudflareTunnels'
import { useIsRoot } from '../../../hooks/useIsRoot'

/** Starts the tunnel on this server's connector; the token never reaches the browser. */
export function RunHere({ tunnelId }: Readonly<{ tunnelId: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const start = useRunTunnelHere()
  const isRoot = useIsRoot()
  const [error, setError] = useState('')
  const [confirm, setConfirm] = useState(false)
  const [started, setStarted] = useState(false)
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, t)),
  )
  const run = (replace: boolean) => {
    setError('')
    setConfirm(false)
    void stepUp.run(async () => {
      try {
        await start.mutateAsync({ id: tunnelId, replace })
        setStarted(true)
      } catch (err) {
        if (!isConnectorInUse(err)) throw err
        setConfirm(true)
      }
    })
  }
  return (
    <div className="space-y-2">
      <Button
        type="button"
        disabled={!isRoot || start.isPending || started}
        onClick={() => run(false)}
      >
        {t('tunnels.run.runHere')}
      </Button>
      {isRoot ? null : (
        <p className="text-xs text-muted-foreground">
          {t('tunnels.run.needsRoot')}
        </p>
      )}
      {started ? (
        <p role="status" className="text-sm text-tone-success">
          {t('tunnels.run.started')}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={t('tunnels.run.replaceTitle')}
        description={t('tunnels.run.replaceBody')}
        confirmLabel={t('tunnels.run.replaceConfirm')}
        onConfirm={() => run(true)}
      />
      {stepUp.dialog}
    </div>
  )
}
