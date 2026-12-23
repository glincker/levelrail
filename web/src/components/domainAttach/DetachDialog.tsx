import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../hooks/useHubStepUp'
import { useCloudflareCan } from '../../queries/cloudflareGrants'
import {
  isDnsNotManaged,
  stepsOf,
  useDetachDomain,
  type DetachResult,
} from '../../queries/domainAttach'
import { RecordList, StepsStrip } from './PlanParts'

export function DetachDialog({
  appId,
  hostname,
  onClose,
}: Readonly<{ appId: string; hostname: string; onClose: () => void }>) {
  const { t } = useTranslation('domainAttach')
  const { t: tHub } = useTranslation('cloudflareHub')
  const detach = useDetachDomain()
  const canDns = useCloudflareCan('cloudflare.dns.write')
  const [removeDns, setRemoveDns] = useState(false)
  const [force, setForce] = useState(false)
  const [notManaged, setNotManaged] = useState(false)
  const [plan, setPlan] = useState<DetachResult | null>(null)
  const [error, setError] = useState('')
  const [steps, setSteps] = useState<DetachResult['steps']>([])
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, tHub)),
  )
  const input = {
    app_id: appId,
    hostname,
    remove_dns: removeDns,
    force,
  }
  const fail = (e: unknown) => {
    if (isDnsNotManaged(e)) setNotManaged(true)
    else setError(hubStepUpMessage(e, tHub))
    setSteps(stepsOf(e))
  }
  const { mutate } = detach
  // The preview reruns whenever an option changes, so Detach matches it.
  useEffect(() => {
    mutate(
      {
        input: { app_id: appId, hostname, remove_dns: removeDns, force },
        dryRun: true,
      },
      {
        onSuccess: (r) => {
          setPlan(r)
          setSteps([])
        },
        onError: fail,
      },
    )
    // fail only sets state, so it stays out of the dependencies.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [mutate, appId, hostname, removeDns, force])

  const run = async () => {
    await detach.mutateAsync({ input, dryRun: false })
    toast.add({ type: 'success', title: t('detached', { host: hostname }) })
    onClose()
  }
  const confirm = () => {
    setError('')
    const go = () => run()
    void (force ? stepUp.run(go) : go()).catch(fail)
  }
  const planned = plan?.dns?.planned ?? []

  return (
    <ModalShell
      open
      onOpenChange={(o) => !o && onClose()}
      size="md"
      focusBody
      className="menu-surface-solid"
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('detachTitle', { host: hostname })}</DialogTitle>
          <DialogDescription>
            {t('detachBody', { app: appId })}
          </DialogDescription>
        </ModalHeader>
        <div className="flex items-center gap-2">
          <Checkbox
            id="dd-dns"
            checked={removeDns}
            disabled={!canDns}
            onCheckedChange={(c) => {
              setRemoveDns(c === true)
              setError('')
              setNotManaged(false)
              if (c !== true) setForce(false)
            }}
          />
          <Label htmlFor="dd-dns">{t('removeDns')}</Label>
        </div>
        {!canDns ? (
          <p className="text-xs text-muted-foreground">{t('noGrant')}</p>
        ) : null}
        {notManaged ? (
          <div role="alert" className="grid gap-2 text-sm">
            <p>{t('notManaged')}</p>
            <div className="flex items-center gap-2">
              <Checkbox
                id="dd-force"
                checked={force}
                onCheckedChange={(c) => setForce(c === true)}
              />
              <Label htmlFor="dd-force">{t('force')}</Label>
            </div>
            <p className="text-xs text-destructive">{t('forceWarning')}</p>
          </div>
        ) : null}
        {planned.length > 0 ? <RecordList records={planned} /> : null}
        <StepsStrip steps={plan?.steps ?? steps} />
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={
              detach.isPending ||
              (!plan && !notManaged) ||
              (notManaged && !force)
            }
            onClick={confirm}
          >
            {t('detach')}
          </Button>
        </ModalFooter>
        {stepUp.dialog}
      </div>
    </ModalShell>
  )
}

// ref: 5e9556331c88
