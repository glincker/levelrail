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
import {
  useCreateMonitor,
  useTestMonitor,
  useUpdateMonitor,
} from '../../queries/monitors'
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
import { CopyCommandButton } from '../CopyCommandButton'
import { activeClient } from '../../lib/cliCommand'
import { monitorCommand } from '../../lib/createCommands'
import { PasteToFill, type PasteFilled } from '../forms/PasteToFill'
import { usePasteT } from '../forms/usePasteT'
import { parseMonitorTarget, type MonitorTarget } from './monitorTarget'
import { ApiStepsEditor } from './ApiStepsEditor'
import { ReplyChecksEditor } from './ReplyChecksEditor'
import { WebSocketHeadersField } from './WebSocketHeadersField'
import {
  buildSteps,
  draftsFrom,
  parseHeaders,
  type StepDraft,
} from '../../lib/monitorSteps'
import {
  checkDrafts,
  toHeaderChecks,
  toJsonChecks,
  type CheckDraft,
} from '../../lib/monitorChecks'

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
  api: DEFAULT_INTERVAL_SECONDS,
  websocket: DEFAULT_INTERVAL_SECONDS,
}
const DEFAULT_TLS_PORT = '443'
const KINDS: MonitorKind[] = [
  'http',
  'api',
  'tcp',
  'heartbeat',
  'tls',
  'dns',
  'ping',
  'websocket',
]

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
  // An api monitor's url is its first step's, so only the steps are compared.
  if (monitor.kind !== 'api' && (input.url ?? '') !== (monitor.url ?? ''))
    out.url = input.url
  if (monitor.kind === 'http') {
    const json = input.json ?? []
    const stored = toJsonChecks(
      checkDrafts(monitor.json?.map((c) => ({ key: c.path, ...c }))),
    )
    if (JSON.stringify(json) !== JSON.stringify(stored)) out.json = json
    const headers = input.response_headers ?? []
    const storedHeaders = toHeaderChecks(
      checkDrafts(
        monitor.response_headers?.map((c) => ({ key: c.name, ...c })),
      ),
    )
    if (JSON.stringify(headers) !== JSON.stringify(storedHeaders))
      out.response_headers = headers
  }
  if (input.headers) out.headers = input.headers
  if (monitor.kind === 'api' && input.steps) {
    const stored = buildSteps(draftsFrom(monitor.steps), monitor.steps)
    if (
      !stored.ok ||
      JSON.stringify(stored.steps) !== JSON.stringify(input.steps)
    )
      out.steps = input.steps
  }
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

// The settings of a duplicated monitor that the form has no field for.
function hiddenSettings(m: Monitor): Partial<CreateMonitorInput> {
  return {
    ...(m.method ? { method: m.method } : {}),
    ...(m.expect?.length ? { expect: m.expect } : {}),
    ...(m.contains ? { contains: m.contains } : {}),
    ...(m.follow_redirects ? { follow_redirects: true } : {}),
    ...(m.link_confirm_failures
      ? { link_confirm_failures: m.link_confirm_failures }
      : {}),
    ...(m.link_recovery_seconds
      ? { link_recovery_seconds: m.link_recovery_seconds }
      : {}),
  }
}

// Header values and step bodies are write only, so a copy cannot carry them.
function losesSecrets(m: Monitor): boolean {
  return Boolean(
    m.header_names?.length ||
    m.steps?.some((s) => s.header_names?.length || s.has_body),
  )
}

function initialLocations(monitor?: Monitor, copy?: Monitor): string[] {
  const source = monitor ?? copy
  if (source?.locations?.length) return source.locations
  return copy?.node_id ? [copy.node_id] : [CONTROL_PLANE]
}

// With a monitor the form edits it inside a modal; without one it creates,
// prefilled from duplicateOf when given.
export function MonitorForm({
  monitor,
  duplicateOf,
  onDone,
}: {
  monitor?: Monitor
  duplicateOf?: Monitor
  onDone: () => void
}) {
  const source = monitor ?? duplicateOf
  const { t } = useTranslation('monitors')
  const create = useCreateMonitor()
  const update = useUpdateMonitor()
  const test = useTestMonitor()
  const pending = create.isPending || update.isPending
  const [kind, setKind] = useState<MonitorKind>(source?.kind ?? 'http')
  const [url, setUrl] = useState(source?.url ?? '')
  const [host, setHost] = useState(source?.host ?? '')
  const [port, setPort] = useState(numberText(source?.port))
  const [name, setName] = useState(
    duplicateOf
      ? t('duplicate.name', { name: duplicateOf.name })
      : (monitor?.name ?? ''),
  )
  const [nameTouched, setNameTouched] = useState(Boolean(source))
  const [interval, setIntervalValue] = useState(
    String(source?.interval_seconds ?? DEFAULT_INTERVAL_SECONDS),
  )
  const [timeout, setTimeoutValue] = useState(
    String(source?.timeout_ms ?? DEFAULT_TIMEOUT_MS),
  )
  const [grace, setGrace] = useState(numberText(source?.grace_seconds))
  const [warnDays, setWarnDays] = useState(numberText(source?.warn_days))
  const [critDays, setCritDays] = useState(numberText(source?.crit_days))
  const [created, setCreated] = useState<Monitor | null>(null)
  const [statusLink, setStatusLink] = useState(source?.status_link ?? false)
  const [sdkCheckIns, setSdkCheckIns] = useState(source?.sdk_check_ins ?? false)
  const [locations, setLocations] = useState<string[]>(() =>
    initialLocations(monitor, duplicateOf),
  )
  const [steps, setSteps] = useState<StepDraft[]>(() =>
    draftsFrom(source?.steps),
  )
  const built = buildSteps(steps, monitor?.steps)
  const [jsonChecks, setJsonChecks] = useState<CheckDraft[]>(() =>
    checkDrafts(source?.json?.map((c) => ({ key: c.path, ...c }))),
  )
  const [headerChecks, setHeaderChecks] = useState<CheckDraft[]>(() =>
    checkDrafts(source?.response_headers?.map((c) => ({ key: c.name, ...c }))),
  )
  const [wsHeaders, setWsHeaders] = useState('')
  const [clearWsHeaders, setClearWsHeaders] = useState(false)
  const storedHeaderNames = monitor?.header_names ?? []
  const parsedWsHeaders = parseHeaders(wsHeaders)
  // Untouched headers are left out so the server keeps what it stored.
  const headersInput = wsHeaders.trim()
    ? (parsedWsHeaders ?? undefined)
    : clearWsHeaders && storedHeaderNames.length
      ? {}
      : undefined
  const urlKind = kind === 'http' || kind === 'websocket'
  const remoteKind = kind === 'http' || kind === 'tcp'
  // An empty selection would silently fall back to a control plane check.
  const noLocation = remoteKind && locations.length === 0
  const hostKind = kind === 'tcp' || kind === 'tls'
  const nameKind = kind === 'dns' || kind === 'ping'
  const [error, setError] = useState<string | null>(null)
  const tp = usePasteT()
  const [offer, setOffer] = useState<MonitorTarget | null>(null)

  const changeKind = (next: MonitorKind) => {
    setKind(next)
    setOffer(null)
    setIntervalValue(String(DEFAULT_INTERVAL_BY_KIND[next]))
    if (next === 'tls' && !port) setPort(DEFAULT_TLS_PORT)
  }

  const applyTarget = (target: MonitorTarget) => {
    if (target.kind !== kind) changeKind(target.kind)
    setOffer(null)
    if (target.url) setUrl(target.url)
    if (target.host) setHost(target.host)
    if (target.port) setPort(target.port)
  }

  const fillFromPaste = (target: MonitorTarget): PasteFilled => {
    const before = { kind, url, host, port, interval }
    applyTarget(target)
    const filled = [
      'kind',
      target.url && 'url',
      target.host && 'host',
      target.port && 'port',
    ].filter((f): f is string => Boolean(f))
    return {
      what: tp('monitor.what', { kind: t(`form.${target.kind}`) }),
      fields: filled.map((f) => tp(`field.${f}`)),
      undo: () => {
        setKind(before.kind)
        setUrl(before.url)
        setHost(before.host)
        setPort(before.port)
        setIntervalValue(before.interval)
      },
    }
  }

  // Offers, never applies: the paste still lands in the field it was aimed at.
  const offerFor = (pasted: string) => {
    if (monitor) return
    const target = parseMonitorTarget(pasted)
    const fits =
      !target ||
      (target.kind === 'ping' && kind !== 'http') ||
      (target.kind === kind &&
        (kind === 'http' || target.host === pasted.trim()))
    setOffer(fits ? null : target)
  }

  const autoNameUrl = urlKind
    ? url
    : kind === 'api'
      ? (steps[0]?.url ?? '')
      : ''
  const effectiveName = nameTouched
    ? name
    : name || suggestMonitorName(autoNameUrl)

  const buildInput = (): CreateMonitorInput => ({
    ...(duplicateOf?.kind === kind ? hiddenSettings(duplicateOf) : {}),
    name: effectiveName || (urlKind ? url : host || kind),
    kind,
    interval_seconds: Number(interval),
    timeout_ms: Number(timeout),
    ...(statusLink ? { status_link: true } : {}),
    ...(remoteKind && locations.some((l) => l !== CONTROL_PLANE)
      ? { locations }
      : {}),
    ...(urlKind ? { url } : {}),
    ...(kind === 'http' && jsonChecks.length
      ? { json: toJsonChecks(jsonChecks) }
      : {}),
    ...(kind === 'http' && headerChecks.length
      ? { response_headers: toHeaderChecks(headerChecks) }
      : {}),
    ...(kind === 'websocket' && headersInput ? { headers: headersInput } : {}),
    ...(kind === 'api' && built.ok ? { steps: built.steps } : {}),
    ...(hostKind ? { host, port: Number(port) } : {}),
    ...(nameKind ? { host } : {}),
    ...(kind === 'heartbeat' && grace ? { grace_seconds: Number(grace) } : {}),
    ...(kind === 'heartbeat' && sdkCheckIns ? { sdk_check_ins: true } : {}),
    ...(kind === 'tls' && warnDays ? { warn_days: Number(warnDays) } : {}),
    ...(kind === 'tls' && critDays ? { crit_days: Number(critDays) } : {}),
  })

  // Mirrors what the browser's own field checks let through to submit.
  const submittable =
    !noLocation &&
    (!urlKind || URL.canParse(url)) &&
    (kind !== 'websocket' || (/^wss?:/i.test(url) && !!parsedWsHeaders)) &&
    (!(hostKind || nameKind) || host.trim() !== '') &&
    (!hostKind || (Number(port) >= 1 && Number(port) <= 65535))
  // The command line form of an api monitor needs a steps file, so none is offered.
  const command =
    !source && submittable && kind !== 'api'
      ? monitorCommand(activeClient(), buildInput())
      : null

  // An edit leaves stored secrets out of the input, so a test would mislead.
  const testable =
    kind !== 'heartbeat' &&
    test.error?.status !== 404 &&
    !(monitor && (kind === 'api' || storedHeaderNames.length > 0))
  // A result belongs to the input it ran, so any later edit hides it.
  const testCurrent =
    test.variables !== undefined &&
    JSON.stringify(test.variables) === JSON.stringify(buildInput())
  const testButton = testable ? (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={test.isPending || !submittable || (kind === 'api' && !built.ok)}
      onClick={() => {
        test.mutate(buildInput())
      }}
    >
      {test.isPending ? t('form.testing') : t('form.test')}
    </Button>
  ) : null

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    if (kind === 'api' && !built.ok) {
      setError(t(`form.steps.error.${built.code}`, { n: built.step }))
      return
    }
    if (kind === 'websocket' && !parsedWsHeaders) {
      setError(t('form.websocketHeadersError'))
      return
    }
    const input = buildInput()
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
      {duplicateOf ? (
        <div className="basis-full space-y-1 text-xs">
          <p className="text-sm font-medium">
            {t('duplicate.title', { name: duplicateOf.name })}
          </p>
          {losesSecrets(duplicateOf) ? (
            <p role="alert" className="text-destructive">
              {t('duplicate.secretsLost')}
            </p>
          ) : null}
          {duplicateOf.kind === 'heartbeat' ? (
            <p className="text-muted-foreground">{t('duplicate.newPingUrl')}</p>
          ) : null}
        </div>
      ) : null}
      {!source && kind !== 'api' ? (
        <div className="basis-full">
          <PasteToFill
            label={tp('monitor.label')}
            accepts={tp('monitor.accepts')}
            placeholder="https://example.com/health"
            parse={parseMonitorTarget}
            fill={fillFromPaste}
          />
        </div>
      ) : null}
      <div className="space-y-1">
        <Label htmlFor="monitor-kind">{t('form.kind')}</Label>
        <NativeSelect
          id="monitor-kind"
          value={kind}
          disabled={Boolean(monitor)}
          title={monitor ? t('edit.kindHint') : undefined}
          onChange={(e) => {
            changeKind(parseKind(e.target.value))
          }}
        >
          <option value="http">{t('form.http')}</option>
          <option value="api">{t('form.api')}</option>
          <option value="tcp">{t('form.tcp')}</option>
          <option value="heartbeat">{t('form.heartbeat')}</option>
          <option value="tls">{t('form.tls')}</option>
          <option value="dns">{t('form.dns')}</option>
          <option value="ping">{t('form.ping')}</option>
          <option value="websocket">{t('form.websocket')}</option>
        </NativeSelect>
      </div>
      {urlKind ? (
        <div className="min-w-48 flex-1 space-y-1">
          <Label htmlFor="monitor-url">{t('form.url')}</Label>
          <Input
            id="monitor-url"
            type="url"
            required
            pattern={kind === 'websocket' ? '[Ww][Ss][Ss]?://.+' : undefined}
            placeholder={
              kind === 'websocket'
                ? 'wss://example.com/socket'
                : t('form.urlPlaceholder')
            }
            value={url}
            onChange={(e) => {
              setUrl(e.target.value)
            }}
            onPaste={(e) => {
              offerFor(e.clipboardData.getData('text'))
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
            onPaste={(e) => {
              offerFor(e.clipboardData.getData('text'))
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
              onPaste={(e) => {
                offerFor(e.clipboardData.getData('text'))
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
      {offer ? (
        <div className="flex basis-full flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <p role="status">
            {tp('monitor.offer', { kind: t(`form.${offer.kind}`) })}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              applyTarget(offer)
            }}
          >
            {tp('monitor.apply')}
          </Button>
        </div>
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
      {kind === 'http' ? (
        <ReplyChecksEditor
          json={jsonChecks}
          headers={headerChecks}
          onJson={setJsonChecks}
          onHeaders={setHeaderChecks}
        />
      ) : null}
      {kind === 'websocket' ? (
        <WebSocketHeadersField
          value={wsHeaders}
          storedNames={storedHeaderNames}
          clear={clearWsHeaders}
          onChange={setWsHeaders}
          onClear={setClearWsHeaders}
        />
      ) : null}
      {kind === 'api' ? (
        <ApiStepsEditor
          steps={steps}
          stored={monitor?.steps}
          onChange={setSteps}
        />
      ) : null}
      {remoteKind ? (
        <LocationPicker value={locations} onChange={setLocations} />
      ) : null}
      {monitor ? (
        <ModalFooter>
          {testButton}
          {submit}
        </ModalFooter>
      ) : (
        <>
          {submit}
          {testButton}
          <CopyCommandButton command={command} />
        </>
      )}
      {testable && testCurrent && test.data ? (
        <p
          role="status"
          className={cn(
            'basis-full text-xs',
            test.data.ok ? 'text-tone-success' : 'text-destructive',
          )}
        >
          {t(test.data.ok ? 'form.testOk' : 'form.testFailed', {
            ms: test.data.latency_ms,
          })}
          {test.data.code
            ? ` ${t('form.testCode', { code: test.data.code })}`
            : ''}
          {test.data.reason ? ` ${test.data.reason}` : ''}
        </p>
      ) : null}
      {testable && testCurrent && test.error ? (
        <p role="alert" className="basis-full text-xs text-destructive">
          {t('form.testError', { message: test.error.message })}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="basis-full text-xs text-destructive">
          {error}
        </p>
      ) : null}
    </form>
  )
}
