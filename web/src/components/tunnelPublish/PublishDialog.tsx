import { useId, useRef, useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ExternalLinkGlassIcon,
} from '@thesvg/ui-react'
import { StatusPill } from '@/components/kit/StatusPill'
import type { Tone } from '@/components/kit/tone'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { cn } from '@/lib/utils'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { BrandTile } from '../BrandLogoBadge'
import { useCloudflareConnected } from '../../hooks/useCloudflareSource'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import { useTunnels } from '../../queries/cloudflareTunnels'
import { useCloudflareZones } from '../../queries/cloudflareZones'
import {
  isPlanChanged,
  usePublishAdvice,
  usePublishTunnel,
  type PublishChange,
  type PublishResult,
} from '../../queries/tunnelPublish'
import { publishErrorMessage } from './publishError'
import { PublishPath } from './PublishPath'
import { suggestHostname } from './suggestHostname'

const ACTION_TONE: Record<PublishChange['action'], Tone> = {
  create: 'success',
  start: 'success',
  keep: 'neutral',
  internal: 'info',
  replace: 'warning',
  remove: 'danger',
}

interface Props {
  app: string
  domains?: string[]
  onClose: () => void
}

function PublishForm({
  app,
  domains,
  onClose,
  nameRef,
}: Readonly<Props & { nameRef: RefObject<HTMLInputElement | null> }>) {
  const { t } = useTranslation('tunnelPublish')
  const { t: tHub } = useTranslation('cloudflareHub')
  const { t: tTunnel } = useTranslation('cloudflareTunnel')
  const id = useId()
  const connected = useCloudflareConnected()
  const zones = useCloudflareZones(connected).data?.zones ?? []
  const tunnels = useTunnels().data?.tunnels.filter((tn) => tn.managed) ?? []
  const advice = usePublishAdvice(app).data
  const publish = usePublishTunnel()
  const [sub, setSub] = useState<string | null>(null)
  const [zone, setZone] = useState<string | null>(null)
  const [tunnelId, setTunnelId] = useState('')
  const [plan, setPlan] = useState<PublishResult | null>(null)
  const [confirmed, setConfirmed] = useState(false)
  const [result, setResult] = useState<PublishResult | null>(null)
  const [error, setError] = useState('')
  const fail = (e: unknown) => {
    // A stale preview is dropped so the next publish matches what is shown.
    if (isPlanChanged(e)) {
      setPlan(null)
      setConfirmed(false)
    }
    setError(publishErrorMessage(e, t, tHub))
  }
  const stepUp = useHubStepUp('cloudflare', fail)

  const suggested = suggestHostname(
    app,
    domains,
    zones.map((z) => z.name),
  )
  const subName = sub ?? suggested.sub
  const zoneName = zone ?? suggested.zone
  const hostname = subName.trim() ? `${subName.trim()}.${zoneName}` : zoneName
  const needs = plan?.needs_confirm ?? []
  const live = result?.check_result === 'ok'
  const input = (dry: boolean) => ({
    app_id: app,
    hostname,
    tunnel_id: tunnelId || undefined,
    dry_run: dry,
    overwrite: !dry && confirmed && needs.some((n) => n !== 'connector'),
    replace_connector: !dry && confirmed && needs.includes('connector'),
  })
  // Any edit drops the preview so Publish matches what was shown.
  const edit = (set: (v: string) => void) => (v: string) => {
    set(v)
    setPlan(null)
    setConfirmed(false)
    setError('')
  }
  const preview = () => {
    setError('')
    publish.mutate(input(true), { onSuccess: setPlan, onError: fail })
  }
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      setResult(
        await publish.mutateAsync({
          ...input(false),
          plan_hash: plan?.plan_hash,
        }),
      )
    })
  }

  return (
    <div className="space-y-6">
      {!connected ? (
        <div className="space-y-2 text-sm text-foreground">
          <p className="text-base font-medium">{t('notConnected')}</p>
          {advice?.service ? (
            <p className="break-words text-muted-foreground">
              {t('manual', { service: advice.service })}
            </p>
          ) : null}
        </div>
      ) : result ? (
        <div role="status" className="flex items-start gap-3">
          {live ? (
            <CircleCheckGlassIcon
              aria-hidden="true"
              className="size-8 shrink-0 text-tone-success"
            />
          ) : (
            <CircleAlertGlassIcon
              aria-hidden="true"
              className="size-8 shrink-0 text-tone-warning"
            />
          )}
          <div className="min-w-0 space-y-0.5">
            <p className="text-base font-medium text-foreground">
              {t(live ? 'done.live' : 'done.pending')}
            </p>
            {live ? (
              <p className="text-sm break-all text-muted-foreground">
                {result.hostname}
              </p>
            ) : result.check_result ? (
              <p className="text-sm text-muted-foreground">
                {tTunnel(`check.result.${result.check_result}`)}
              </p>
            ) : null}
          </div>
        </div>
      ) : (
        <div className="grid gap-3 sm:grid-cols-3">
          <Field>
            <FieldLabel htmlFor={`${id}-sub`}>{t('name')}</FieldLabel>
            <Input
              id={`${id}-sub`}
              ref={nameRef}
              value={subName}
              autoComplete="off"
              spellCheck={false}
              className="font-mono"
              onChange={(e) => edit(setSub)(e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-zone`}>{t('zone')}</FieldLabel>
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
          <Field>
            <FieldLabel htmlFor={`${id}-tunnel`}>{t('tunnel')}</FieldLabel>
            <NativeSelect
              id={`${id}-tunnel`}
              value={tunnelId}
              onChange={(e) => edit(setTunnelId)(e.target.value)}
            >
              <option value="">{t('autoTunnel')}</option>
              {tunnels.map((tn) => (
                <option key={tn.id} value={tn.id}>
                  {tn.name}
                </option>
              ))}
            </NativeSelect>
          </Field>
        </div>
      )}
      {connected ? (
        // The change list says the same on a phone, so it gets the room.
        <div className={cn(plan && !result && 'max-sm:hidden')}>
          <PublishPath
            app={app}
            hostname={result?.hostname ?? hostname}
            tunnel={(result ?? plan)?.tunnel_name}
            service={(result ?? plan ?? advice)?.service}
            state={result ? (live ? 'ok' : 'warn') : 'idle'}
          />
        </div>
      ) : null}
      {connected && !plan && !result && advice?.advice.recommended ? (
        <p role="note" className="flex items-start gap-2 text-sm">
          <CircleCheckGlassIcon
            aria-hidden="true"
            className="mt-0.5 size-4 shrink-0 text-tone-success"
          />
          <span>
            <span className="font-medium">
              {t(`advice.${advice.advice.recommended}`)}
            </span>{' '}
            {t(`reason.${advice.advice.reason}`)}
          </span>
        </p>
      ) : null}
      {plan && !result ? (
        <div aria-live="polite" className="space-y-2">
          <h3 className="text-sm font-semibold">{t('willChange')}</h3>
          <ul className="divide-y divide-border rounded-lg border border-border text-sm">
            {plan.changes.map((c) => (
              <li
                key={c.id}
                className="grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-1 px-3 py-2.5 sm:grid-cols-[9rem_11rem_1fr]"
              >
                <span>
                  <StatusPill
                    tone={ACTION_TONE[c.action]}
                    label={t(`action.${c.action}`)}
                  />
                </span>
                <span className="font-medium text-foreground">
                  {t(`change.${c.id}`)}
                </span>
                {c.detail ? (
                  <TruncatedText
                    text={c.detail}
                    className="text-muted-foreground max-sm:col-span-2"
                  />
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {needs.length > 0 && !result ? (
        <Label className="flex items-start gap-3 rounded-lg border border-tone-warning-border bg-tone-warning-soft p-3 text-sm font-normal">
          <Checkbox
            checked={confirmed}
            onCheckedChange={(on) => setConfirmed(on === true)}
          />
          <span>
            {t('confirmReplace', {
              items: needs.map((n) => t(`change.${n}`)).join(', '),
            })}
          </span>
        </Label>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      ) : null}
      <ModalFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t(result ? 'close' : 'cancel')}
        </Button>
        {!connected ? (
          <Button nativeButton={false} render={<a href="/hubs/cloudflare" />}>
            {t('connect')}
          </Button>
        ) : result ? (
          live ? (
            <Button
              nativeButton={false}
              render={
                <a
                  href={`https://${result.hostname}`}
                  target="_blank"
                  rel="noreferrer"
                />
              }
            >
              {tTunnel('health.open')}
              <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
            </Button>
          ) : null
        ) : plan ? (
          <Button
            type="button"
            disabled={publish.isPending || (needs.length > 0 && !confirmed)}
            onClick={apply}
          >
            {t(publish.isPending ? 'publishing' : 'publish')}
          </Button>
        ) : (
          <Button
            type="button"
            disabled={publish.isPending || !zoneName}
            onClick={preview}
          >
            {t('preview')}
          </Button>
        )}
      </ModalFooter>
      {stepUp.dialog}
    </div>
  )
}

/** Mounted only while open, so app lists do not query per row. */
export default function PublishDialog(props: Readonly<Props>) {
  const { t } = useTranslation('tunnelPublish')
  const nameRef = useRef<HTMLInputElement>(null)
  return (
    <ModalShell
      open
      initialFocus={nameRef}
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      size="lg"
      logo={
        <BrandTile name="cloudflare" label={t('path.cloudflare')} size="sm" />
      }
      title={t('title', { app: props.app })}
    >
      <PublishForm {...props} nameRef={nameRef} />
    </ModalShell>
  )
}
