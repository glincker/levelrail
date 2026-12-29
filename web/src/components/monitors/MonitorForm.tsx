import { copyText } from '@/lib/clipboard'
import { NativeSelect } from '@/components/ui/native-select'
import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { suggestMonitorName } from '@/lib/monitors'
import { ModalFooter } from '@/components/ui/modal-shell'
import { useCreateMonitor, useUpdateMonitor } from '../../queries/monitors'
import type {
  CreateMonitorInput,
  Monitor,
  MonitorKind,
  UpdateMonitorInput,
} from '../../types/monitor'
import {
  CONTROL_PLANE,
  LOCATIONS_ERROR_ID,
  LocationPicker,
} from './LocationPicker'
import { serverUrl, useServerBase } from '../../lib/serverAddress'

// Defaults are the common case so a URL alone is enough to save.
const DEFAULT_INTERVAL_SECONDS = 60
const DEFAULT_TIMEOUT_MS = 5000
// Cron jobs and certificates change slowly, so their intervals start long.
const DEFAULT_INTERVAL_BY_KIND: Record<MonitorKind, number> = {
  http: DEFAULT_INTERVAL_SECONDS,
  tcp: DEFAULT_INTERVAL_SECONDS,
  heartbeat: 3600,
  tls: 86400,
  dns: DEFAULT_INTERVAL_SECONDS,
  ping: DEFAULT_INTERVAL_SECONDS,
}
const DEFAULT_TLS_PORT = '443'
const KINDS: MonitorKind[] = ['http', 'tcp', 'heartbeat', 'tls', 'dns', 'ping']

function parseKind(v: string): MonitorKind {
  return KINDS.find((k) => k === v) ?? 'http'
}

function pingCurl(base: string, path: string): string {
  return `curl -fsS -m 10 --retry 3 ${serverUrl(base, path)}`
}

export function PingPanel({
  monitor,
  onDone,
}: {
  monitor: Monitor
  onDone: () => void
}) {
  const { t } = useTranslation('monitors')
  const { base } = useServerBase()
  const line = pingCurl(base, monitor.ping_path ?? '')
  return (
    <div className="space-y-2 rounded-lg border border-border bg-card p-3">
      <p className="text-sm font-medium">{t('form.pingTitle')}</p>
      <div className="flex items-center gap-2">
        <code className="min-w-0 flex-1 rounded bg-muted px-2 py-1 font-mono text-xs break-all">
          {line}
        </code>
        <Button
          type="button"
          size="icon-sm"
          variant="outline"
          aria-label={t('form.copy')}
          onClick={() => {
            void copyText(line, undefined, { title: t('form.copied') })
          }}
        >
          <CopyGlassIcon className="size-5" aria-hidden="true" />
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">{t('form.pingHint')}</p>
      <Button type="button" size="sm" onClick={onDone}>
        {t('form.done')}
      </Button>
    </div>
  )
}

function numberText(n: number | undefined): string {
  return n ? String(n) : ''
}

// changedFields keeps an edit to what the user touched, so untouched settings are never rewritten.
function changedFields(
  monitor: Monitor,
  input: CreateMonitorInput,
): UpdateMonitorInput {
  const out: UpdateMonitorInput = {}
  if (input.name !== monitor.name) out.name = input.name
  if (input.interval_seconds !== monitor.interval_seconds)
    out.interval_seconds = input.interval_seconds
  if (monitor.kind !== 'heartbeat' && input.timeout_ms !== monitor.timeout_ms)
    out.timeout_ms = input.timeout_ms
  if ((input.url ?? '') !== (monitor.url ?? '')) out.url = input.url
  if ((input.host ?? '') !== (monitor.host ?? '')) out.host = input.host
  if ((input.port ?? 0) !== (monitor.port ?? 0)) out.port = input.port
  // Zero means the server default, which is how a cleared field is sent.
  if ((input.grace_seconds ?? 0) !== (monitor.grace_seconds ?? 0))
    out.grace_seconds = input.grace_seconds ?? 0
  if (
    monitor.kind === 'heartbeat' &&
    (input.sdk_check_ins ?? false) !== (monitor.sdk_check_ins ?? false)
  )
    out.sdk_check_ins = input.sdk_check_ins ?? false
  if ((input.warn_days ?? 0) !== (monitor.warn_days ?? 0))
    out.warn_days = input.warn_days ?? 0
  if ((input.crit_days ?? 0) !== (monitor.crit_days ?? 0))
    out.crit_days = input.crit_days ?? 0
  if ((input.status_link ?? false) !== (monitor.status_link ?? false)) {
    out.status_link = input.status_link ?? false
    out.link_confirm_failures = monitor.link_confirm_failures ?? 0
    out.link_recovery_seconds = monitor.link_recovery_seconds ?? 0
  }
  const before = monitor.locations?.length ? monitor.locations : [CONTROL_PLANE]
  const after = input.locations ?? [CONTROL_PLANE]
  if ([...before].sort().join() !== [...after].sort().join())
    out.locations = after
  return out
}

// With a monitor the form edits it inside a modal; without one it creates.
export function MonitorForm({
  monitor,
  onDone,
}: {
  monitor?: Monitor
  onDone: () => void
}) {
  const { t } = useTranslation('monitors')
  const create = useCreateMonitor()
  const update = useUpdateMonitor()
  const pending = create.isPending || update.isPending
  const [kind, setKind] = useState<MonitorKind>(monitor?.kind ?? 'http')
  const [url, setUrl] = useState(monitor?.url ?? '')
  const [host, setHost] = useState(monitor?.host ?? '')
  const [port, setPort] = useState(numberText(monitor?.port))
  const [name, setName] = useState(monitor?.name ?? '')
  const [nameTouched, setNameTouched] = useState(Boolean(monitor))
  const [interval, setIntervalValue] = useState(
    String(monitor?.interval_seconds ?? DEFAULT_INTERVAL_SECONDS),
  )
  const [timeout, setTimeoutValue] = useState(
    String(monitor?.timeout_ms ?? DEFAULT_TIMEOUT_MS),
  )
  const [grace, setGrace] = useState(numberText(monitor?.grace_seconds))
  const [warnDays, setWarnDays] = useState(numberText(monitor?.warn_days))
  const [critDays, setCritDays] = useState(numberText(monitor?.crit_days))
  const [created, setCreated] = useState<Monitor | null>(null)
  const [statusLink, setStatusLink] = useState(monitor?.status_link ?? false)
  const [sdkCheckIns, setSdkCheckIns] = useState(
    monitor?.sdk_check_ins ?? false,
  )
  const [locations, setLocations] = useState<string[]>(
    monitor?.locations?.length ? monitor.locations : [CONTROL_PLANE],
  )
  const remoteKind = kind === 'http' || kind === 'tcp'
  // An empty selection would silently fall back to a control plane check.
  const noLocation = remoteKind && locations.length === 0
  const hostKind = kind === 'tcp' || kind === 'tls'
  const nameKind = kind === 'dns' || kind === 'ping'
  const [error, setError] = useState<string | null>(null)

  const effectiveName =
    nameTouched || kind !== 'http' ? name : name || suggestMonitorName(url)

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    const input: CreateMonitorInput = {
      name: effectiveName || (kind === 'http' ? url : host || kind),
      kind,
      interval_seconds: Number(interval),
      timeout_ms: Number(timeout),
      ...(statusLink ? { status_link: true } : {}),
      ...(remoteKind && locations.some((l) => l !== CONTROL_PLANE)
        ? { locations }
        : {}),
      ...(kind === 'http' ? { url } : {}),
      ...(hostKind ? { host, port: Number(port) } : {}),
      ...(nameKind ? { host } : {}),
      ...(kind === 'heartbeat' && grace
        ? { grace_seconds: Number(grace) }
        : {}),
      ...(kind === 'heartbeat' && sdkCheckIns ? { sdk_check_ins: true } : {}),
      ...(kind === 'tls' && warnDays ? { warn_days: Number(warnDays) } : {}),
      ...(kind === 'tls' && critDays ? { crit_days: Number(critDays) } : {}),
    }
    if (monitor) {
      const changes = changedFields(monitor, input)
      if (Object.keys(changes).length === 0) {
        onDone()
        return
      }
      update.mutate(
        { id: monitor.id, input: changes },
        {
          onSuccess: (m) => {
            toast.add({
              title: t('edit.done', { name: m.name }),
              type: 'success',
            })
            onDone()
          },
          onError: (err) => {
            setError(t('edit.error', { message: err.message }))
          },
        },
      )
      return
    }
    create.mutate(input, {
      onSuccess: (m) => {
        toast.add({
          title: t('form.created', { name: m.name }),
          type: 'success',
        })
        if (m.ping_path) setCreated(m)
        else onDone()
      },
      onError: (err) => {
        setError(t('form.error', { message: err.message }))
      },
    })
  }

  const idleLabel = monitor ? t('edit.save') : t('form.save')
  const pendingLabel = monitor ? t('edit.saving') : t('form.saving')
  const submit = (
    <Button
      type="submit"
      size="sm"
      disabled={pending || noLocation}
      aria-describedby={noLocation ? LOCATIONS_ERROR_ID : undefined}
    >
      {pending ? pendingLabel : idleLabel}
    </Button>
  )

  if (created) return <PingPanel monitor={created} onDone={onDone} />

  return (
    <form
      onSubmit={onSubmit}
      className={cn(
        'flex flex-wrap items-end gap-3',
        !monitor && 'rounded-lg border border-border bg-card p-3',
      )}
    >
      <div className="space-y-1">
        <Label htmlFor="monitor-kind">{t('form.kind')}</Label>
        <NativeSelect
          id="monitor-kind"
          value={kind}
          disabled={Boolean(monitor)}
          title={monitor ? t('edit.kindHint') : undefined}
          onChange={(e) => {
            const next = parseKind(e.target.value)
            setKind(next)
            setIntervalValue(String(DEFAULT_INTERVAL_BY_KIND[next]))
            if (next === 'tls' && !port) setPort(DEFAULT_TLS_PORT)
          }}
        >
          <option value="http">{t('form.http')}</option>
          <option value="tcp">{t('form.tcp')}</option>
          <option value="heartbeat">{t('form.heartbeat')}</option>
          <option value="tls">{t('form.tls')}</option>
          <option value="dns">{t('form.dns')}</option>
          <option value="ping">{t('form.ping')}</option>
        </NativeSelect>
      </div>
      {kind === 'http' ? (
        <div className="min-w-48 flex-1 space-y-1">
          <Label htmlFor="monitor-url">{t('form.url')}</Label>
          <Input
            id="monitor-url"
            type="url"
            required
            placeholder={t('form.urlPlaceholder')}
            value={url}
            onChange={(e) => {
              setUrl(e.target.value)
            }}
          />
        </div>
      ) : null}
      {nameKind ? (
        <div className="min-w-36 flex-1 space-y-1">
          <Label htmlFor="monitor-host">{t('form.host')}</Label>
          <Input
            id="monitor-host"
            required
            value={host}
            onChange={(e) => {
              setHost(e.target.value)
            }}
          />
        </div>
      ) : null}
      {hostKind ? (
        <>
          <div className="min-w-36 flex-1 space-y-1">
            <Label htmlFor="monitor-host">{t('form.host')}</Label>
            <Input
              id="monitor-host"
              required
              value={host}
              onChange={(e) => {
                setHost(e.target.value)
              }}
            />
          </div>
          <div className="w-24 space-y-1">
            <Label htmlFor="monitor-port">{t('form.port')}</Label>
            <Input
              id="monitor-port"
              type="number"
              min={1}
              max={65535}
              required
              value={port}
              onChange={(e) => {
                setPort(e.target.value)
              }}
            />
          </div>
        </>
      ) : null}
      {kind === 'heartbeat' ? (
        <div className="w-28 space-y-1" title={t('form.graceHint')}>
          <Label htmlFor="monitor-grace">{t('form.grace')}</Label>
          <Input
            id="monitor-grace"
            type="number"
            min={0}
            placeholder={t('form.serverDefault')}
            value={grace}
            onChange={(e) => {
              setGrace(e.target.value)
            }}
          />
        </div>
      ) : null}
      {kind === 'tls' ? (
        <>
          <div className="w-28 space-y-1" title={t('form.daysHint')}>
            <Label htmlFor="monitor-warn">{t('form.warnDays')}</Label>
            <Input
              id="monitor-warn"
              type="number"
              min={1}
              placeholder={t('form.serverDefault')}
              value={warnDays}
              onChange={(e) => {
                setWarnDays(e.target.value)
              }}
            />
          </div>
          <div className="w-28 space-y-1" title={t('form.daysHint')}>
            <Label htmlFor="monitor-crit">{t('form.critDays')}</Label>
            <Input
              id="monitor-crit"
              type="number"
              min={1}
              placeholder={t('form.serverDefault')}
              value={critDays}
              onChange={(e) => {
                setCritDays(e.target.value)
              }}
            />
          </div>
        </>
      ) : null}
      <div className="min-w-32 flex-1 space-y-1">
        <Label htmlFor="monitor-name">{t('form.name')}</Label>
        <Input
          id="monitor-name"
          value={effectiveName}
          onChange={(e) => {
            setName(e.target.value)
            setNameTouched(true)
          }}
        />
      </div>
      <div className="w-24 space-y-1">
        <Label htmlFor="monitor-interval">{t('form.interval')}</Label>
        <Input
          id="monitor-interval"
          type="number"
          min={1}
          value={interval}
          onChange={(e) => {
            setIntervalValue(e.target.value)
          }}
        />
      </div>
      {kind !== 'heartbeat' ? (
        <div className="w-28 space-y-1">
          <Label htmlFor="monitor-timeout">{t('form.timeout')}</Label>
          <Input
            id="monitor-timeout"
            type="number"
            min={1}
            value={timeout}
            onChange={(e) => {
              setTimeoutValue(e.target.value)
            }}
          />
        </div>
      ) : null}
      <div className="flex items-center gap-2 pb-1.5">
        <Checkbox
          id="monitor-status-link"
          checked={statusLink}
          onCheckedChange={(v) => {
            setStatusLink(v)
          }}
        />
        <Label htmlFor="monitor-status-link" title={t('form.statusLinkHint')}>
          {t('form.statusLink')}
        </Label>
      </div>
      {kind === 'heartbeat' ? (
        <div className="basis-full space-y-1">
          <div className="flex items-center gap-2">
            <Checkbox
              id="monitor-sdk-check-ins"
              checked={sdkCheckIns}
              aria-describedby="monitor-sdk-check-ins-hint"
              onCheckedChange={(v) => {
                setSdkCheckIns(v)
              }}
            />
            <Label htmlFor="monitor-sdk-check-ins">
              {t('form.sdkCheckIns')}
            </Label>
          </div>
          <p
            id="monitor-sdk-check-ins-hint"
            className="text-xs text-muted-foreground"
          >
            {t('form.sdkCheckInsHint')}
          </p>
        </div>
      ) : null}
      {remoteKind ? (
        <LocationPicker value={locations} onChange={setLocations} />
      ) : null}
      {monitor ? <ModalFooter>{submit}</ModalFooter> : submit}
      {error ? (
        <p role="alert" className="basis-full text-xs text-destructive">
          {error}
        </p>
      ) : null}
    </form>
  )
}
