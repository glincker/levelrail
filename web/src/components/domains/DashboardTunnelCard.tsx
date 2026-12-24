import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Field, FieldLabel } from '@/components/ui/field'
import { GlassTile } from '@/components/ui/glass-tile'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { useCloudflareConnected } from '../../hooks/useCloudflareSource'
import { hubStepUpMessage, useHubStepUp } from '../../hooks/useHubStepUp'
import {
  useCloudflareTunnelStatus,
  useDashboardTunnel,
  type DashboardTunnelPlan,
} from '../../queries/cloudflareTunnel'
import { useTunnels } from '../../queries/cloudflareTunnels'
import { useCloudflareZones } from '../../queries/cloudflareZones'
import { ServiceUrl } from '../cloudflareTunnel/ServiceUrl'
import { RailRow } from '../account/AccountCardStates'
import { BrandIcon } from '../BrandIcon'

const DEFAULT_SUBDOMAIN = 'panel'

function DashboardTunnelForm({ onClose }: Readonly<{ onClose: () => void }>) {
  const { t } = useTranslation('cloudflareTunnel')
  const { t: tHub } = useTranslation('cloudflareHub')
  const id = useId()
  const zones = useCloudflareZones(true).data?.zones ?? []
  const tunnels = useTunnels().data?.tunnels.filter((tn) => tn.managed) ?? []
  const run = useDashboardTunnel()
  const [sub, setSub] = useState(DEFAULT_SUBDOMAIN)
  const [zone, setZone] = useState(
    () => new URLSearchParams(window.location.search).get('tunnelZone') ?? '',
  )
  const [tunnelId, setTunnelId] = useState('')
  const [plan, setPlan] = useState<DashboardTunnelPlan | null>(null)
  const [confirmed, setConfirmed] = useState(false)
  const [result, setResult] = useState<DashboardTunnelPlan | null>(null)
  const done = result !== null
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(hubStepUpMessage(e, tHub)),
  )
  const zoneName = zone || (zones[0]?.name ?? '')
  const hostname = sub.trim() ? `${sub.trim()}.${zoneName}` : zoneName
  const needs = plan?.needs_confirm ?? []
  const input = (dry: boolean) => ({
    hostname,
    tunnel_id: tunnelId || undefined,
    dry_run: dry,
    overwrite:
      !dry &&
      confirmed &&
      needs.some((n) => n !== 'connector' && n !== 'passkey_reset'),
    accept_passkey_reset: !dry && confirmed && needs.includes('passkey_reset'),
    replace_connector: !dry && confirmed && needs.includes('connector'),
  })
  // Any edit drops the preview so Apply matches what was shown.
  const edit = (set: (v: string) => void) => (v: string) => {
    set(v)
    setPlan(null)
    setConfirmed(false)
    setError('')
  }
  const preview = () => {
    setError('')
    run.mutate(input(true), {
      onSuccess: setPlan,
      onError: (e) => setError(hubStepUpMessage(e, tHub)),
    })
  }
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      setResult(await run.mutateAsync(input(false)))
    })
  }
  return (
    <div className="space-y-3">
      <p
        role="note"
        className="rounded-lg bg-tone-warning-soft p-3 text-sm text-foreground"
      >
        {t('dashboard.warning')}{' '}
        <a href="/settings/account" className="underline underline-offset-4">
          {t('next.twoFactor')}
        </a>
        {', '}
        <a
          href="/hubs/cloudflare?tab=access"
          className="underline underline-offset-4"
        >
          {t('next.access')}
        </a>
      </p>
      {done ? (
        <>
          {result.url_set ? (
            <p role="status" className="text-sm text-tone-success">
              {t('dashboard.urlSet', { url: `https://${result.hostname}` })}
            </p>
          ) : (
            <div role="status" className="space-y-2">
              <p className="text-sm text-tone-warning">
                {t('dashboard.urlPending')}{' '}
                {result.check_result
                  ? t(`check.result.${result.check_result}`)
                  : null}
              </p>
              <Button
                type="button"
                variant="outline"
                disabled={run.isPending}
                onClick={apply}
              >
                {t('dashboard.retry')}
              </Button>
            </div>
          )}
        </>
      ) : (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor={`${id}-sub`}>
              {t('dashboard.subdomain')}
            </FieldLabel>
            <Input
              id={`${id}-sub`}
              value={sub}
              autoComplete="off"
              spellCheck={false}
              className="font-mono"
              onChange={(e) => edit(setSub)(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-zone`}>
              {t('dashboard.zone')}
            </FieldLabel>
            <NativeSelect
              id={`${id}-zone`}
              value={zoneName}
              onChange={(e) => edit(setZone)(e.target.value)}
            >
              {zones.map((z) => (
                <option key={z.id} value={z.name}>
                  {z.name}
                </option>
              ))}
            </NativeSelect>
          </Field>
          <Field className="sm:col-span-2">
            <FieldLabel htmlFor={`${id}-tunnel`}>
              {t('dashboard.tunnel')}
            </FieldLabel>
            <NativeSelect
              id={`${id}-tunnel`}
              value={tunnelId}
              onChange={(e) => edit(setTunnelId)(e.target.value)}
            >
              <option value="">{t('dashboard.autoTunnel')}</option>
              {tunnels.map((tn) => (
                <option key={tn.id} value={tn.id}>
                  {tn.name}
                </option>
              ))}
            </NativeSelect>
          </Field>
        </div>
      )}
      {plan && !done ? (
        <ul className="space-y-1 text-sm" aria-live="polite">
          {plan.changes.map((c) => (
            <li key={c.id} className="flex flex-wrap gap-x-2">
              <span className="font-medium">
                {t(`dashboard.action.${c.action}`)}
              </span>
              <span>{t(`dashboard.change.${c.id}`)}</span>
              <span className="font-mono text-xs break-all text-muted-foreground">
                {c.detail}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      {plan?.passkey_warning && !done ? (
        <p role="alert" className="text-sm text-tone-warning">
          {plan.passkey_warning}
        </p>
      ) : null}
      {needs.length > 0 && !done ? (
        <label className="flex items-start gap-2 text-sm">
          <input
            type="checkbox"
            checked={confirmed}
            onChange={(e) => setConfirmed(e.target.checked)}
          />
          {t('dashboard.confirm')}
        </label>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t(done ? 'dashboard.close' : 'dashboard.cancel')}
        </Button>
        {done ? null : plan ? (
          <Button
            type="button"
            disabled={run.isPending || (needs.length > 0 && !confirmed)}
            onClick={apply}
          >
            {t('dashboard.apply')}
          </Button>
        ) : (
          <Button
            type="button"
            disabled={run.isPending || !zoneName}
            onClick={preview}
          >
            {t('dashboard.preview')}
          </Button>
        )}
      </ModalFooter>
      {stepUp.dialog}
    </div>
  )
}

/** The dashboard behind a Cloudflare tunnel: one click with the hub, values to paste without it. */
export function DashboardTunnelCard() {
  const { t } = useTranslation('cloudflareTunnel')
  const connected = useCloudflareConnected()
  const settings = useCloudflareTunnelStatus(true).data
  const [open, setOpen] = useState(false)
  const url = settings?.services?.dashboard
  return (
    <section aria-label={t('dashboard.title')}>
      <Card size="sm">
        <CardContent>
          <RailRow
            icon={
              <GlassTile tone={url ? 'success' : 'muted'} size="sm">
                <BrandIcon name="cloudflare" className="size-5" />
              </GlassTile>
            }
            title={<h2>{t('dashboard.title')}</h2>}
            hint={
              url ? (
                <ServiceUrl url={url} label={t('steps.dashboardLabel')} />
              ) : undefined
            }
          >
            <div className="flex flex-wrap items-center gap-3 pl-11 text-xs">
              {connected ? (
                <>
                  <Button type="button" size="xs" onClick={() => setOpen(true)}>
                    {t('dashboard.open')}
                  </Button>
                  <a
                    href="/settings/cloudflare-tunnel"
                    className="underline underline-offset-4"
                  >
                    {t('routes.status')}
                  </a>
                </>
              ) : (
                <>
                  <Button
                    size="xs"
                    variant="outline"
                    render={<a href="/hubs/cloudflare" />}
                    nativeButton={false}
                  >
                    {t('dashboard.connect')}
                  </Button>
                  <a
                    href="/settings/cloudflare-tunnel"
                    className="underline underline-offset-4"
                  >
                    {t('dashboard.manual')}
                  </a>
                </>
              )}
            </div>
          </RailRow>
        </CardContent>
      </Card>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('dashboard.title')}
      >
        <DashboardTunnelForm onClose={() => setOpen(false)} />
      </ModalShell>
    </section>
  )
}
