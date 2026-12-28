import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useIsRoot } from '@/hooks/useIsRoot'
import { ApiError } from '../../lib/apiError'
import { BrandLogoBadge } from '../BrandLogoBadge'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { useSetRuntimeSetting } from '../../queries/runtimeSettings'
import {
  LAN_DNS_PRIVATE_SETTING,
  useLanDnsAction,
  useLanDnsStatus,
  type LanDnsAction,
  type LanDnsHeld,
  type LanDnsKind,
  type LanDnsResult,
  type LanDnsStatus,
} from '../../queries/lanDns'
import { formatDateTime } from '../../lib/formatDate'

const POLL_MS = Number(import.meta.env.VITE_LAN_DNS_POLL_MS ?? 30_000)

const SERVERS: Record<LanDnsKind, { name: string; logo: string }> = {
  pihole: { name: 'Pi-hole', logo: 'pi-hole' },
  adguard: { name: 'AdGuard Home', logo: 'adguard-home' },
  technitium: { name: 'Technitium', logo: 'technitium-dns' },
  opnsense: { name: 'OPNsense', logo: 'opnsense' },
  mikrotik: { name: 'MikroTik', logo: 'mikrotik' },
  unifi: { name: 'UniFi', logo: 'ubiquiti' },
}
const WITH_USERNAME: readonly LanDnsKind[] = ['adguard', 'opnsense', 'mikrotik']
const KINDS = Object.keys(SERVERS) as LanDnsKind[]

export default function LanDnsCard({ id }: { id?: string }) {
  const { t } = useTranslation('lanDns')
  const isRoot = useIsRoot()
  const status = useLanDnsStatus(isRoot, POLL_MS)
  // Kept here so what a disconnect left behind stays visible after the card switches to the form.
  const flow = useFlow()
  return (
    <SettingsSection
      id={id}
      icon={<GlobeGlassIcon size="1.2em" />}
      title={t('title')}
      description={t('description')}
      summary={t('description')}
    >
      <div className="space-y-3 px-4 py-3">
        {!isRoot ? (
          <p className="text-sm text-muted-foreground">{t('readOnly')}</p>
        ) : status.isPending ? (
          <p className="text-sm text-muted-foreground" role="status">
            {t('loading')}
          </p>
        ) : status.isError ? (
          <LoadError
            error={status.error}
            onRetry={() => void status.refetch()}
          />
        ) : status.data.connected ? (
          <Connected status={status.data} flow={flow} />
        ) : (
          <ConnectForm
            detected={status.data.effective_address ?? ''}
            flow={flow}
          />
        )}
      </div>
    </SettingsSection>
  )
}

function Connected({ status, flow }: { status: LanDnsStatus; flow: Flow }) {
  const { t } = useTranslation('lanDns')
  const server = status.kind ? SERVERS[status.kind] : undefined
  const run = status.last_run
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <BrandLogoBadge logoId={server?.logo} />
        <span className="text-sm font-medium">{server?.name}</span>
        <span className="break-all font-mono text-sm">{status.url}</span>
        <Badge variant={run?.error ? 'destructive' : run ? 'success' : 'muted'}>
          {t(run?.error ? 'failing' : run ? 'inSync' : 'waiting')}
        </Badge>
      </div>
      {run ? (
        <p className="text-sm text-muted-foreground">
          {t('lastSync', { at: formatDateTime(run.at) })}
        </p>
      ) : null}
      {run?.error ? (
        <p className="break-words text-sm text-tone-danger" role="alert">
          {run.error}
        </p>
      ) : null}
      {status.records.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('noNames', { zone: status.zone })}
        </p>
      ) : (
        <Lines
          title={t('names')}
          lines={status.records.map((r) => `${r.name} → ${r.value}`)}
        />
      )}
      {flow.result && !flow.result.run ? null : (
        <Lines title={t('pending')} lines={heldLines(run?.pending ?? [])} />
      )}
      {flow.result ? null : (
        <Taken conflicts={run?.conflicts ?? []} skipped={run?.skipped ?? []} />
      )}
      <p className="text-sm text-muted-foreground">{t('trustNote')}</p>
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          disabled={flow.pending}
          onClick={() => flow.preview({ action: 'sync' })}
        >
          {t('check')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={flow.pending}
          onClick={() => flow.preview({ action: 'disconnect', force: false })}
        >
          {t('disconnect')}
        </Button>
      </div>
      <Outcome flow={flow} />
    </div>
  )
}

function ConnectForm({ detected, flow }: { detected: string; flow: Flow }) {
  const { t } = useTranslation('lanDns')
  const [kind, setKind] = useState<LanDnsKind>('pihole')
  const [form, setForm] = useState({
    url: '',
    username: '',
    credential: '',
    zone: 'home.arpa',
    address: '',
  })
  const field = (
    key: keyof typeof form,
    label: string,
    extra: { placeholder?: string; type?: string; className?: string } = {},
  ) => (
    <div className="space-y-1.5">
      <Label htmlFor={`lan-dns-${key}`}>{label}</Label>
      <Input
        id={`lan-dns-${key}`}
        type={extra.type ?? 'text'}
        autoComplete={extra.type === 'password' ? 'new-password' : 'off'}
        className={extra.className ?? 'w-56 font-mono'}
        placeholder={extra.placeholder}
        value={form[key]}
        onChange={(e) => {
          setForm({ ...form, [key]: e.target.value })
          flow.reset()
        }}
      />
    </div>
  )
  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        flow.preview({
          action: 'connect',
          kind,
          ...form,
          username: WITH_USERNAME.includes(kind) ? form.username : '',
        })
      }}
    >
      <div
        role="radiogroup"
        aria-label={t('serverLabel')}
        className="flex flex-wrap gap-2"
      >
        {KINDS.map((k) => (
          <label
            key={k}
            className="flex cursor-pointer items-center gap-2 rounded-md border border-border px-3 py-2 text-sm has-checked:border-primary has-focus-visible:ring-2 has-focus-visible:ring-ring"
          >
            <input
              type="radio"
              name="lan-dns-kind"
              className="sr-only"
              checked={kind === k}
              onChange={() => {
                setKind(k)
                flow.reset()
              }}
            />
            <BrandLogoBadge logoId={SERVERS[k].logo} className="size-6" />
            {SERVERS[k].name}
          </label>
        ))}
      </div>
      <div className="flex flex-wrap items-end gap-3">
        {field('url', t('urlLabel'), { placeholder: 'http://192.168.1.2' })}
        {WITH_USERNAME.includes(kind)
          ? field('username', t('usernameLabel'))
          : null}
        {field('credential', t(`credential.${kind}`), { type: 'password' })}
        {field('zone', t('zoneLabel'), { className: 'w-40 font-mono' })}
        {field('address', t('addressLabel'), {
          placeholder: detected,
          className: 'w-40 font-mono',
        })}
        <Button
          type="submit"
          disabled={
            flow.pending ||
            form.url.trim() === '' ||
            form.credential === '' ||
            form.zone.trim() === ''
          }
        >
          {t('test')}
        </Button>
      </div>
      <Outcome flow={flow} />
    </form>
  )
}

interface Flow {
  request?: LanDnsAction
  result?: LanDnsResult
  error: Error | null
  pending: boolean
  preview: (request: LanDnsAction) => void
  confirm: () => void
  allowPrivate: () => void
  reset: () => void
}

function useFlow(): Flow {
  const [request, setRequest] = useState<LanDnsAction>()
  const act = useLanDnsAction()
  const setting = useSetRuntimeSetting()
  const preview = (next: LanDnsAction) => {
    setRequest(next)
    act.mutate({ request: next })
  }
  return {
    request,
    result: act.data,
    error: setting.error ?? act.error,
    pending: act.isPending || setting.isPending,
    preview,
    confirm: () => {
      if (request && act.data) {
        act.mutate({ request, planHash: act.data.plan.hash })
      }
    },
    allowPrivate: () => {
      setting.mutate(
        { key: LAN_DNS_PRIVATE_SETTING, value: true, confirmWeakening: true },
        { onSuccess: () => request && preview(request) },
      )
    },
    reset: () => {
      act.reset()
      setting.reset()
    },
  }
}

function Outcome({ flow }: { flow: Flow }) {
  const { t } = useTranslation('lanDns')
  const { request, result, error } = flow
  const forget =
    request?.action === 'disconnect' && !request.force ? (
      <Button
        type="button"
        variant="outline"
        disabled={flow.pending}
        onClick={() => flow.preview({ action: 'disconnect', force: true })}
      >
        {t('forget')}
      </Button>
    ) : null
  if (error) {
    const blocked =
      error instanceof ApiError && error.code === 'private_network_blocked'
    return (
      <div className="space-y-2">
        <p className="break-words text-sm text-tone-danger" role="alert">
          {blocked ? t('privateBlocked') : error.message}
        </p>
        {blocked ? (
          <Button
            type="button"
            variant="outline"
            disabled={flow.pending}
            onClick={flow.allowPrivate}
          >
            {t('allowPrivate')}
          </Button>
        ) : null}
        {forget}
      </div>
    )
  }
  if (!result || !request) return null
  const { plan, run, leftover } = result
  const add = run ? run.added : plan.add
  const remove = run ? run.removed : plan.remove
  const idle = add.length + remove.length + plan.pending.length === 0
  return (
    <div
      className="space-y-2 rounded-md border border-border p-3"
      role="status"
    >
      {result.code === 'plan_changed' ? (
        <p className="text-sm text-tone-warning">{t('planChanged')}</p>
      ) : null}
      {run?.error ? (
        <p className="break-words text-sm text-tone-danger">{run.error}</p>
      ) : run ? (
        <p className="text-sm font-medium">{t('done')}</p>
      ) : null}
      {idle ? (
        <p className="text-sm text-muted-foreground">{t('nothing')}</p>
      ) : null}
      <Lines
        title={t(run ? 'added' : 'willAdd')}
        lines={add.map((r) => `${r.name} → ${r.value}`)}
      />
      <Lines
        title={t(run ? 'removed' : 'willRemove')}
        lines={remove.map((r) => `${r.name} → ${r.value}`)}
      />
      {run ? null : (
        <>
          <Lines title={t('approves')} lines={heldLines(plan.pending)} />
          <Lines title={t('newZones')} lines={plan.new_zones} />
        </>
      )}
      <Taken conflicts={plan.conflicts} skipped={plan.skipped} />
      {leftover ? (
        <Lines
          title={t('leftover')}
          lines={[
            ...leftover.map((r) => `${r.name} → ${r.value}`),
            ...(result.leftover_zones ?? []),
          ]}
        />
      ) : (
        <Lines
          title={t('present')}
          lines={plan.present.map((r) => `${r.name} → ${r.value}`)}
        />
      )}
      {run?.error ? forget : null}
      {run || (idle && request.action === 'sync') ? null : (
        <Button
          type="button"
          variant={request.action === 'disconnect' ? 'destructive' : 'default'}
          disabled={flow.pending}
          onClick={flow.confirm}
        >
          {t(`confirm.${request.action}`)}
        </Button>
      )}
    </div>
  )
}

const heldLines = (held: LanDnsHeld[]) =>
  held.map((h) => `${h.name} (${h.app})`)

function Taken({
  conflicts,
  skipped,
}: {
  conflicts: LanDnsResult['plan']['conflicts']
  skipped: string[]
}) {
  const { t } = useTranslation('lanDns')
  return (
    <>
      <Lines
        title={t('conflicts')}
        lines={conflicts.map((c) =>
          t('conflict', {
            name: c.name,
            have: c.have.join(', '),
            want: c.want,
          }),
        )}
      />
      <Lines title={t('skipped')} lines={skipped} />
    </>
  )
}

function Lines({ title, lines }: { title: string; lines: string[] }) {
  if (lines.length === 0) return null
  return (
    <div>
      <p className="text-sm text-muted-foreground">{title}</p>
      <ul className="space-y-0.5 font-mono text-sm">
        {lines.map((l) => (
          <li key={l} className="break-all">
            {l}
          </li>
        ))}
      </ul>
    </div>
  )
}

// ref: 099f0d8e9f6e
