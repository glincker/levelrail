import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import { CfApiError } from '../../../queries/cloudflareApi'
import {
  CERT_SSL_MODES,
  isOriginNotReady,
  useSetSslMode,
  type CertZone,
  type SslMode,
  type SslModePlan,
} from '../../../queries/cloudflareCerts'
import { certErrorMessage } from './certErrors'

export function SslModeControl({
  zone,
  canWrite,
}: Readonly<{ zone: CertZone; canWrite: boolean }>) {
  const { t } = useTranslation('cloudflareHub')
  const set = useSetSslMode()
  const [target, setTarget] = useState<SslMode | null>(null)
  const [plan, setPlan] = useState<SslModePlan | null>(null)
  const [force, setForce] = useState(false)
  const [error, setError] = useState('')
  const reset = () => {
    setTarget(null)
    setPlan(null)
    setForce(false)
    setError('')
  }
  const fail = (e: unknown) => {
    if (isOriginNotReady(e) && e instanceof CfApiError) {
      setPlan((p) => (p ? { ...p, missing: e.missing ?? p.missing } : p))
      setError(t('certs.ssl.notReady'))
      return
    }
    setError(certErrorMessage(e, t))
  }
  const stepUp = useHubStepUp('cloudflare', fail)
  const choose = (mode: SslMode) => {
    if (mode === zone.ssl_mode) return
    reset()
    setTarget(mode)
    set.mutate(
      { zone: zone.zone_id, mode, dry_run: true, force: false },
      {
        onSuccess: (r) => setPlan(r as SslModePlan),
        onError: (e) => setError(hubStepUpMessage(e, t)),
      },
    )
  }
  const apply = () => {
    if (!target) return
    setError('')
    void stepUp.run(async () => {
      await set.mutateAsync({
        zone: zone.zone_id,
        mode: target,
        dry_run: false,
        force,
      })
      toast.add({ type: 'success', title: t('certs.ssl.applied') })
      reset()
    }, plan?.step_up?.reason)
  }
  const missing = plan?.missing ?? []
  const blocked = missing.length > 0 && !force
  return (
    <div className="grid gap-1">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm">{t('certs.ssl.label')}</span>
        <SegmentedControl
          aria-label={t('certs.ssl.labelFor', { zone: zone.zone })}
          value={zone.ssl_mode}
          disabled={!canWrite || set.isPending}
          onValueChange={choose}
          options={CERT_SSL_MODES.map((m) => ({
            value: m,
            label: t(`certs.ssl.mode.${m}`),
          }))}
        />
      </div>
      <p className="text-xs text-muted-foreground">
        {t(`certs.ssl.risk.${zone.ssl_mode}`)}
      </p>
      {target ? (
        <ModalShell
          open={true}
          onOpenChange={(o) => !o && !set.isPending && reset()}
          size="sm"
          title={t('certs.ssl.confirmTitle', { zone: zone.zone })}
          subtitle={t('certs.ssl.change', {
            from: t(`certs.ssl.mode.${zone.ssl_mode}`),
            to: t(`certs.ssl.mode.${target}`),
          })}
          focusBody
        >
          <div className="grid gap-4">
            <p className="text-sm text-muted-foreground">
              {t(`certs.ssl.risk.${target}`)}
            </p>
            {plan?.critical ? (
              <p className="text-sm">{t('certs.ssl.critical')}</p>
            ) : null}
            {missing.length > 0 ? (
              <div className="grid gap-1.5">
                <p className="text-sm font-medium">{t('certs.ssl.missing')}</p>
                <ul className="grid gap-0.5 font-mono text-xs">
                  {missing.map((h) => (
                    <li key={h}>{h}</li>
                  ))}
                </ul>
                <label className="flex items-center gap-2 text-sm">
                  <Switch checked={force} onCheckedChange={setForce} />
                  {t('certs.ssl.force')}
                </label>
              </div>
            ) : null}
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
            <ModalFooter>
              <Button type="button" variant="ghost" onClick={reset}>
                {t('cancel')}
              </Button>
              <Button
                type="button"
                variant={plan?.critical ? 'destructive' : 'default'}
                disabled={!plan || blocked || set.isPending}
                onClick={apply}
              >
                {t('certs.ssl.apply')}
              </Button>
            </ModalFooter>
            {stepUp.dialog}
          </div>
        </ModalShell>
      ) : null}
    </div>
  )
}

// ref: d244f8f23614
