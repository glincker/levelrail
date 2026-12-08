import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useSetTraceSwitch, useTraceSwitch } from '../../queries/traceSwitch'
import type {
  TraceSwitch,
  TraceSwitchIssue,
  TraceSwitchVar,
} from '../../types/traces'
import { formatDateTime } from '@/lib/formatDate'

const AUTO = 'auto'
const RUNTIMES: Record<string, string> = {
  node: 'Node.js',
  deno: 'Deno',
  bun: 'Bun',
  python: 'Python',
  java: 'Java',
  dotnet: '.NET',
  go: 'Go',
  ruby: 'Ruby',
  php: 'PHP',
  rust: 'Rust',
  elixir: 'Elixir',
}
const NOTE_KEYS = {
  deno: 'switch.note.deno',
  node: 'switch.note.node',
  python: 'switch.note.python',
  java: 'switch.note.java',
  dotnet: 'switch.note.dotnet',
  go: 'switch.note.compiled',
  rust: 'switch.note.compiled',
  unknown: 'switch.note.unknown',
} as const
const ISSUE_KEYS = {
  exporter_configured: 'switch.issue.exporter_configured',
  grpc_protocol: 'switch.issue.grpc_protocol',
  static_site: 'switch.issue.static_site',
  secret_policy: 'switch.issue.secret_policy',
  sdk_disabled: 'switch.issue.sdk_disabled',
  exporter_none: 'switch.issue.exporter_none',
  loopback_endpoint: 'switch.issue.loopback_endpoint',
  header_changed: 'switch.issue.header_changed',
  stale_key: 'switch.issue.stale_key',
} as const

function noteKey(runtime: string) {
  return runtime in NOTE_KEYS
    ? NOTE_KEYS[runtime as keyof typeof NOTE_KEYS]
    : 'switch.note.other'
}

const STATE_BADGE = {
  will_add: 'info',
  added: 'success',
  user_set: 'muted',
} as const

function VarRow({ v }: { v: TraceSwitchVar }) {
  const { t } = useTranslation('traces')
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
      <span className="font-mono text-xs text-foreground">{v.name}</span>
      <Badge variant={STATE_BADGE[v.state]}>
        {t(`switch.state.${v.state}`)}
      </Badge>
      {v.sensitive ? (
        <Badge variant="outline">{t('switch.secret')}</Badge>
      ) : null}
      {v.value ? (
        <span className="min-w-0 break-all font-mono text-xs text-muted-foreground">
          {v.value}
        </span>
      ) : null}
    </li>
  )
}

function IssueText({ issue }: { issue: TraceSwitchIssue }) {
  const { t } = useTranslation('traces')
  return issue.code in ISSUE_KEYS
    ? t(ISSUE_KEYS[issue.code as keyof typeof ISSUE_KEYS])
    : issue.message
}

function SpanStatus({ data }: { data: TraceSwitch }) {
  const { t } = useTranslation('traces')
  if (!data.spans) return null
  return (
    <p role="status" className="flex flex-wrap items-center gap-2 text-sm">
      <Badge variant={data.spans.arrived ? 'success' : 'warning'}>
        {data.spans.arrived ? t('switch.arrived') : t('switch.waiting')}
      </Badge>
      <span className="text-muted-foreground">
        {data.spans.arrived && data.spans.last_span_at
          ? t('switch.lastSpan', {
              time: formatDateTime(new Date(data.spans.last_span_at)),
            })
          : t('switch.waitingHint', {
              time: formatDateTime(new Date(data.spans.since)),
            })}
      </span>
    </p>
  )
}

/** TraceSwitchCard previews, turns on and turns off tracing for one app. */
export function TraceSwitchCard({ app }: { app: string }) {
  const { t } = useTranslation('traces')
  const [runtime, setRuntime] = useState('')
  const [endpoint, setEndpoint] = useState('')
  const [draft, setDraft] = useState('')
  const [confirm, setConfirm] = useState(false)
  const status = useTraceSwitch(app, { runtime, endpoint })
  const set = useSetTraceSwitch(app)
  const data = status.data

  function apply(on: boolean) {
    set.mutate(
      { on, runtime, endpoint, confirm },
      {
        onSuccess: (res) => {
          setConfirm(false)
          const state = res.redeploy?.state ?? 'unchanged'
          toast.add({
            title: t(on ? 'switch.onToast' : 'switch.offToast'),
            description: res.kept?.length
              ? t('switch.kept', { keys: res.kept.join(', ') })
              : t(`switch.redeploy.${state}`),
            type: 'success',
          })
        },
        onError: (e) => {
          toast.add({
            title: t('setup.failed'),
            description: e.message,
            type: 'error',
          })
        },
      },
    )
  }

  const blocked = !!data && !data.enabled && data.blockers.length > 0
  const needsConfirm = !!data?.needs_confirm && !confirm
  const canRepair =
    !!data?.enabled &&
    data.blockers.length === 0 &&
    data.vars.some((v) => v.state === 'will_add')

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('switch.title')}</CardTitle>
        <CardDescription>{t('switch.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {status.isPending ? <ListSkeleton rows={3} /> : null}
        {status.error ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('switch.loadError', { message: status.error.message })}
            </AlertDescription>
          </Alert>
        ) : null}
        {data ? (
          <>
            <label className="flex items-center gap-2 text-sm font-medium text-foreground">
              <Switch
                checked={data.enabled}
                disabled={set.isPending || blocked || needsConfirm}
                onCheckedChange={apply}
              />
              {set.isPending
                ? t('switch.working')
                : data.enabled
                  ? t('switch.on')
                  : t('switch.off')}
            </label>
            {data.needs_confirm ? (
              <label className="flex items-center gap-2 text-sm text-foreground">
                <Switch checked={confirm} onCheckedChange={setConfirm} />
                {t('switch.confirm')}
              </label>
            ) : null}
            <SpanStatus data={data} />
            {data.pending_redeploy ? (
              <p className="text-sm text-muted-foreground">
                {t('switch.pendingRedeploy')}
              </p>
            ) : null}
            {!data.enabled ? (
              <div className="flex flex-wrap items-end gap-3">
                <label className="space-y-1 text-xs text-muted-foreground">
                  {t('switch.runtime')}
                  <Select
                    value={runtime || AUTO}
                    onValueChange={(v) => {
                      if (typeof v === 'string') setRuntime(v === AUTO ? '' : v)
                    }}
                  >
                    <SelectTrigger className="w-44">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={AUTO}>
                        {t('switch.detect', {
                          runtime:
                            RUNTIMES[data.runtime] ?? t('switch.unknown'),
                        })}
                      </SelectItem>
                      {Object.entries(RUNTIMES).map(([id, name]) => (
                        <SelectItem key={id} value={id}>
                          {name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </label>
                <label className="min-w-0 flex-1 space-y-1 text-xs text-muted-foreground">
                  {t('setup.endpoint')}
                  <Input
                    type="url"
                    value={draft}
                    placeholder={data.endpoint}
                    onChange={(e) => {
                      setDraft(e.target.value)
                    }}
                    onBlur={() => {
                      setEndpoint(draft.trim())
                    }}
                  />
                </label>
              </div>
            ) : null}
            <p className="text-sm text-muted-foreground">
              {t(noteKey(data.runtime))}
            </p>
            {data.blockers.map((b) => (
              <Alert key={b.code} variant="destructive">
                <AlertDescription>
                  <IssueText issue={b} />
                </AlertDescription>
              </Alert>
            ))}
            {data.warnings.map((w) => (
              <Alert key={w.code}>
                <AlertDescription>
                  <IssueText issue={w} />
                </AlertDescription>
              </Alert>
            ))}
            <div>
              <p className="text-xs font-medium text-muted-foreground">
                {data.enabled ? t('switch.variables') : t('switch.preview')}
              </p>
              <ul className="divide-y divide-border">
                {data.vars.map((v) => (
                  <VarRow key={v.name} v={v} />
                ))}
              </ul>
            </div>
            {canRepair ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={set.isPending || needsConfirm}
                onClick={() => {
                  apply(true)
                }}
              >
                {t('switch.update')}
              </Button>
            ) : null}
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 6899ce88777f
