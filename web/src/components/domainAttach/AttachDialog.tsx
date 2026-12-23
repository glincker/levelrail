import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useCloudflareTunnelStatus } from '../../queries/cloudflareTunnel'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { hubStepUpMessage, useHubStepUp } from '../../hooks/useHubStepUp'
import { appListQueryOptions } from '../../queries/apps'
import { useCloudflareCan } from '../../queries/cloudflareGrants'
import { useTunnels } from '../../queries/cloudflareTunnels'
import {
  stepsOf,
  useAttachDomain,
  type AttachInput,
  type AttachResult,
  type AttachTarget,
} from '../../queries/domainAttach'
import { RecordList, StepsStrip } from './PlanParts'

const HOST_RE = /^(?=.{3,253}$)([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$/i

export function AttachDialog({
  appId = '',
  hostname: initialHostname = '',
  onClose,
}: Readonly<{ appId?: string; hostname?: string; onClose: () => void }>) {
  const { t } = useTranslation('domainAttach')
  const { t: tHub } = useTranslation('cloudflareHub')
  const apps = useQuery(appListQueryOptions())
  const tunnels = useTunnels()
  const canDns = useCloudflareCan('cloudflare.dns.write')
  const canTunnel = useCloudflareCan('cloudflare.tunnels.write')
  const attach = useAttachDomain()
  const services = useCloudflareTunnelStatus(true).data?.services
  const [hostname, setHostname] = useState(initialHostname)
  const [app, setApp] = useState(appId)
  const [target, setTarget] = useState<AttachTarget>('server_ip')
  const [custom, setCustom] = useState('')
  const [tunnelId, setTunnelId] = useState('')
  const [service, setService] = useState('')
  const [proxied, setProxied] = useState(true)
  const [plan, setPlan] = useState<AttachResult | null>(null)
  const [error, setError] = useState('')
  const [steps, setSteps] = useState<AttachResult['steps']>([])
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, tHub)),
  )

  const tunnelList = tunnels.data?.tunnels ?? []
  const tunnel = tunnelId || tunnelList[0]?.id || ''
  const host = hostname.trim().toLowerCase()
  const granted = canDns && (target !== 'tunnel' || canTunnel)
  const valid =
    HOST_RE.test(host) &&
    app !== '' &&
    (target !== 'custom' || custom.trim() !== '') &&
    (target !== 'tunnel' || tunnel !== '')
  const input: AttachInput = {
    app_id: app,
    hostname: host,
    target,
    proxied,
    ...(target === 'custom' ? { custom_target: custom.trim() } : {}),
    ...(target === 'tunnel'
      ? { tunnel_id: tunnel, ...(service ? { service } : {}) }
      : {}),
  }
  // Any edit invalidates the preview so Apply always matches what was shown.
  const edit = <T,>(set: (v: T) => void) => {
    return (v: T) => {
      set(v)
      setPlan(null)
      setError('')
      setSteps([])
    }
  }
  const fail = (e: unknown) => {
    setError(hubStepUpMessage(e, tHub))
    setSteps(stepsOf(e))
  }
  const preview = () => {
    setError('')
    attach.mutate(
      { input, dryRun: true },
      { onSuccess: setPlan, onError: fail },
    )
  }
  const apply = async () => {
    const res = await attach.mutateAsync({ input, dryRun: false })
    setPlan(res)
    toast.add({ type: 'success', title: t('attached', { host }) })
    if (!res.manual) onClose()
  }
  const confirm = () => {
    setError('')
    void stepUp.run(apply).catch(fail)
  }
  const records = plan?.manual ? (plan.records ?? []) : []
  const noGrant = !granted && (canDns || !apps.isPending)

  return (
    <ModalShell
      open
      onOpenChange={(o) => !o && onClose()}
      size="md"
      title={t('attachTitle')}
      subtitle={t('attachBody')}
    >
      <div className="grid gap-3">
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="grid gap-1">
            <Label htmlFor="da-host">{t('hostname')}</Label>
            <Input
              id="da-host"
              value={hostname}
              placeholder={t('hostPlaceholder')}
              autoComplete="off"
              onChange={(e) => edit(setHostname)(e.target.value)}
            />
          </div>
          <div className="grid gap-1">
            <Label htmlFor="da-app">{t('app')}</Label>
            <NativeSelect
              id="da-app"
              value={app}
              onChange={(e) => edit(setApp)(e.target.value)}
            >
              <option value="">{t('appPick')}</option>
              {(apps.data ?? []).map((a) => (
                <option key={a.name} value={a.name}>
                  {a.name}
                </option>
              ))}
            </NativeSelect>
          </div>
          <div className="grid gap-1">
            <Label htmlFor="da-target">{t('target.label')}</Label>
            <NativeSelect
              id="da-target"
              value={target}
              onChange={(e) => edit(setTarget)(e.target.value as AttachTarget)}
            >
              <option value="server_ip">{t('target.serverIp')}</option>
              <option value="tunnel">{t('target.tunnel')}</option>
              <option value="custom">{t('target.custom')}</option>
            </NativeSelect>
          </div>
          {target === 'custom' ? (
            <div className="grid gap-1">
              <Label htmlFor="da-custom">{t('target.customValue')}</Label>
              <Input
                id="da-custom"
                value={custom}
                autoComplete="off"
                onChange={(e) => edit(setCustom)(e.target.value)}
              />
            </div>
          ) : null}
          {target === 'tunnel' ? (
            <>
              <div className="grid gap-1">
                <Label htmlFor="da-tunnel">{t('target.tunnelPick')}</Label>
                <NativeSelect
                  id="da-tunnel"
                  value={tunnel}
                  onChange={(e) => edit(setTunnelId)(e.target.value)}
                >
                  {tunnelList.length === 0 ? (
                    <option value="">{t('target.noTunnels')}</option>
                  ) : null}
                  {tunnelList.map((tn) => (
                    <option key={tn.id} value={tn.id}>
                      {tn.name}
                    </option>
                  ))}
                </NativeSelect>
              </div>
              <div className="grid gap-1 sm:col-span-2">
                <Label htmlFor="da-service">{t('target.service')}</Label>
                <Input
                  id="da-service"
                  value={service}
                  placeholder={services?.apps ?? t('servicePlaceholder')}
                  autoComplete="off"
                  onChange={(e) => edit(setService)(e.target.value)}
                />
                <a
                  href="/settings/cloudflare-tunnel"
                  className="text-xs underline underline-offset-4"
                >
                  {t('target.tunnelPage')}
                </a>
              </div>
            </>
          ) : null}
          <div className="flex items-center gap-2 sm:col-span-2">
            <Switch
              id="da-proxied"
              checked={proxied}
              onCheckedChange={edit(setProxied)}
              aria-labelledby="da-proxied-label"
            />
            <Label id="da-proxied-label" htmlFor="da-proxied">
              {t('proxied')}
            </Label>
          </div>
        </div>
        {noGrant ? (
          <p role="alert" className="text-sm text-muted-foreground">
            {t('noGrant')}
          </p>
        ) : null}
        {plan ? (
          <div className="grid gap-2" aria-live="polite">
            <p className="text-xs font-medium text-muted-foreground">
              {plan.manual ? t('manualTitle') : t('planTitle')}
            </p>
            {plan.manual ? (
              <>
                <p className="text-xs text-muted-foreground">
                  {t('manualBody')}
                </p>
                <RecordList records={records} copyable />
              </>
            ) : plan.record ? (
              <RecordList records={[plan.record]} />
            ) : null}
            <StepsStrip steps={plan.steps} />
          </div>
        ) : null}
        {error ? (
          <div role="alert" className="grid gap-2 text-sm text-destructive">
            <p>{error}</p>
            <StepsStrip steps={steps} />
          </div>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="ghost" onClick={onClose}>
            {plan?.dry_run === false ? t('close') : t('cancel')}
          </Button>
          {plan?.dry_run === false ? null : (
            <>
              <Button
                type="button"
                variant="outline"
                disabled={!valid || !granted || attach.isPending}
                onClick={preview}
              >
                {attach.isPending && !plan ? t('checking') : t('preview')}
              </Button>
              <Button
                type="button"
                disabled={!plan || attach.isPending || plan.manual === true}
                onClick={confirm}
              >
                {t('apply')}
              </Button>
            </>
          )}
        </ModalFooter>
        {stepUp.dialog}
      </div>
    </ModalShell>
  )
}

// ref: 515057637aed
