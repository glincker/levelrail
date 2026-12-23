import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import { CfApiError } from '../../../queries/cloudflareApi'
import {
  isCertInUse,
  useRevokeOrigin,
  type InstallTarget,
  type OriginCert,
  type RevokePlan,
} from '../../../queries/cloudflareCerts'
import { certErrorMessage } from './certErrors'
import { installLabel } from './certModel'

export function RevokeDialog({
  cert,
  onClose,
}: Readonly<{ cert: OriginCert; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const revoke = useRevokeOrigin()
  const [plan, setPlan] = useState<RevokePlan | null>(null)
  const [inUse, setInUse] = useState<InstallTarget[]>([])
  const [force, setForce] = useState(false)
  const [error, setError] = useState('')
  const fail = (e: unknown) => {
    if (isCertInUse(e) && e instanceof CfApiError) {
      setInUse(e.installed ?? [])
      setError(t('certs.revoke.inUse'))
      return
    }
    setError(certErrorMessage(e, t))
  }
  const stepUp = useHubStepUp('cloudflare', fail)
  const preview = () => {
    setError('')
    setInUse([])
    revoke.mutate(
      { id: cert.id, dry_run: true, force },
      { onSuccess: (r) => setPlan(r), onError: fail },
    )
  }
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      await revoke.mutateAsync({ id: cert.id, dry_run: false, force })
      toast.add({ type: 'success', title: t('certs.revoke.done') })
      onClose()
    }, plan?.step_up?.reason)
  }
  return (
    <ModalShell
      open={true}
      onOpenChange={(o) => !o && !revoke.isPending && onClose()}
      size="sm"
      title={t('certs.revoke.title')}
      subtitle={cert.hosts.join(', ')}
      focusBody
    >
      <div className="grid gap-4">
        {plan ? <p className="text-sm">{t('certs.revoke.critical')}</p> : null}
        {inUse.length > 0 ? (
          <div className="grid gap-1.5">
            <ul className="flex flex-wrap gap-1 font-mono text-xs">
              {inUse.map((i) => (
                <li
                  key={installLabel(i)}
                  className="rounded-md bg-muted px-1.5 py-0.5"
                >
                  {installLabel(i)}
                </li>
              ))}
            </ul>
            <label className="flex items-center gap-2 text-sm">
              <Switch
                checked={force}
                onCheckedChange={(v) => {
                  setForce(v)
                  setPlan(null)
                }}
              />
              {t('certs.revoke.force')}
            </label>
          </div>
        ) : null}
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
            variant="outline"
            disabled={revoke.isPending}
            onClick={preview}
          >
            {t('dnsEd.preview')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={!plan || revoke.isPending}
            onClick={apply}
          >
            {t('certs.revoke.apply')}
          </Button>
        </ModalFooter>
        {stepUp.dialog}
      </div>
    </ModalShell>
  )
}

// ref: 90e6ca45acb7
