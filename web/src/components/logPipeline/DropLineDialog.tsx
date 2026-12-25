import { useEffect, useId, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import { ApiError } from '../../lib/apiError'
import { buildDropPattern, patternProblem } from '../../lib/dropPattern'
import { useAlertRules } from '../../queries/alerts'
import {
  logPipelineQueryOptions,
  useLogPipeline,
  usePreviewLogPipeline,
  useSaveLogPipeline,
} from '../../queries/logPipeline'
import { useLogSearch } from '../../queries/logs'
import type { LogSignature } from '../../types/logExplorer'
import type { LogEntry } from '../../types/logs'
import { MAX_LOG_RULES, type LogRule } from '../../types/logPipeline'

const PREVIEW_DEBOUNCE_MS = 400
// Server limit of the preview route; group members get at most half of it.
const PREVIEW_MAX_LINES = 200
const GROUP_LINES = 100
// UTF-8 bytes, under the server's 256 KiB preview body limit with rules.
const PREVIEW_MAX_BYTES = 180_000
// Unrelated text: a pattern that drops any of these drops nearly everything.
const PROBES = ['', 'qzv', '0 ~ qzv']
const EXAMPLES = 3
const LOUD_LEVELS = ['warn', 'error', 'fatal']

type Intent = 'add' | 'remove'
type Status =
  | { kind: 'saved' | 'removed' | 'changed' | 'full' | 'notSaved' }
  | { kind: 'refused'; message: string }
  | { kind: 'unclear'; intent: Intent }
  | { kind: 'readFailed'; message: string }

const sameDrop = (rule: LogRule, pattern: string) =>
  rule.kind === 'drop' && rule.pattern === pattern

const lineKey = (e: LogEntry) => `${e.timestamp} ${e.stream} ${e.message}`

// Group lines first, then other lines of the same window, within the limits.
// The whole group decides membership, so its older lines never count as others.
function pickLines(group: LogEntry[], all: LogEntry[]) {
  const inGroup = new Set(group.map(lineKey))
  const candidates = [
    ...group.slice(-GROUP_LINES).map((entry) => ({ entry, group: true })),
    ...all
      .filter((e) => !inGroup.has(lineKey(e)))
      .map((entry) => ({ entry, group: false })),
  ]
  const encoder = new TextEncoder()
  let bytes = 0
  return candidates.slice(0, PREVIEW_MAX_LINES - PROBES.length).filter((c) => {
    bytes += encoder.encode(JSON.stringify(c.entry.message)).length + 1
    return bytes <= PREVIEW_MAX_BYTES
  })
}

function Examples({ title, lines }: { title: string; lines: LogEntry[] }) {
  if (lines.length === 0) return null
  return (
    <div className="space-y-1">
      <h4 className="text-xs font-medium text-muted-foreground">{title}</h4>
      <ul className="space-y-1">
        {lines.slice(0, EXAMPLES).map((l, i) => (
          <li
            key={i}
            tabIndex={0}
            className="max-h-16 overflow-y-auto rounded bg-muted px-2 py-1 font-mono text-xs break-all"
          >
            {l.message}
          </li>
        ))}
      </ul>
    </div>
  )
}

export default function DropLineDialog({
  appName,
  signature,
  range,
  onClose,
}: Readonly<{
  appName: string
  signature: LogSignature
  range: { from: Date; to: Date }
  onClose: () => void
}>) {
  const { t } = useTranslation('logPipeline')
  const inputId = useId()
  const queryClient = useQueryClient()
  const pipeline = useLogPipeline(appName)
  const save = useSaveLogPipeline(appName)
  const alerts = useAlertRules(appName)
  const all = useLogSearch(appName, { ...range, limit: PREVIEW_MAX_LINES })
  const group = useLogSearch(appName, {
    ...range,
    limit: PREVIEW_MAX_LINES,
    signature: signature.id,
  })
  const preview = usePreviewLogPipeline(appName)
  const [pattern, setPattern] = useState(() =>
    buildDropPattern(signature.template),
  )
  const [status, setStatus] = useState<Status | null>(null)
  const [busy, setBusy] = useState(false)

  const rules = pipeline.data?.rules
  const loaded = all.data && group.data
  const picked =
    group.data && all.data
      ? pickLines(group.data.entries, all.data.entries)
      : []
  const problem = patternProblem(pattern)
  const exists = rules?.some((r) => sameDrop(r, pattern)) ?? false

  // Stored lines are whole records and were not dropped, so multiline and other
  // drop rules are left out: only the new rule's effect is counted.
  const input =
    rules && loaded && picked.length > 0 && !problem
      ? {
          rules: [
            ...rules.filter((r) => r.kind === 'redact' || r.kind === 'parse'),
            { kind: 'drop' as const, pattern },
          ],
          lines: [...PROBES, ...picked.map((p) => p.entry.message)],
        }
      : null
  const inputKey = input ? JSON.stringify(input) : ''
  const { mutate: runPreview } = preview
  useEffect(() => {
    if (!inputKey) return
    const id = setTimeout(() => {
      runPreview(JSON.parse(inputKey) as NonNullable<typeof input>)
    }, PREVIEW_DEBOUNCE_MS)
    return () => {
      clearTimeout(id)
    }
  }, [inputKey, runPreview])

  const current =
    inputKey !== '' && JSON.stringify(preview.variables) === inputKey
  const out = current ? preview.data?.lines : undefined
  const result =
    out && out.length === picked.length + PROBES.length ? out : undefined
  const dropped = (i: number) => result?.[i + PROBES.length]?.dropped === true
  const going = picked.filter((_, i) => dropped(i))
  const staying = picked.filter((_, i) => result && !dropped(i))
  const others = picked.filter((p) => !p.group)
  const othersGoing = going.filter((p) => !p.group)
  const matchesAll =
    !!result &&
    (result.slice(0, PROBES.length).some((l) => l.dropped) ||
      (others.length > 0 && going.length === picked.length))
  const noGroupMatch = !!result && !going.some((p) => p.group)
  const loud = going.filter((p) => LOUD_LEVELS.includes(p.entry.level ?? ''))
  const logAlerts = (alerts.data ?? []).filter(
    (a) =>
      a.enabled && (a.kind === 'log_pattern' || a.kind === 'log_level_rate'),
  ).length
  const canSave = !!result && !matchesAll && !noGroupMatch && !busy

  const readRules = async () =>
    (
      await queryClient.fetchQuery({
        ...logPipelineQueryOptions(appName),
        staleTime: 0,
      })
    ).rules

  const readError = (err: unknown): Status => ({
    kind: 'readFailed',
    message: err instanceof Error ? err.message : '',
  })

  // Reads again after an unclear answer, so nothing is ever resent blindly.
  async function verify(intent: Intent) {
    try {
      const present = (await readRules()).some((r) => sameDrop(r, pattern))
      if (intent === 'add') {
        setStatus({ kind: present ? 'saved' : 'notSaved' })
      } else {
        setStatus({ kind: present ? 'notSaved' : 'removed' })
      }
    } catch {
      setStatus({ kind: 'unclear', intent })
    }
  }

  async function write(intent: Intent) {
    setBusy(true)
    setStatus(null)
    try {
      let fresh: LogRule[]
      try {
        fresh = await readRules()
      } catch (err) {
        setStatus(readError(err))
        return
      }
      const present = fresh.some((r) => sameDrop(r, pattern))
      let next: LogRule[]
      if (intent === 'remove') {
        if (!present) {
          setStatus({ kind: 'removed' })
          return
        }
        next = fresh.filter((r) => !sameDrop(r, pattern))
      } else {
        // An identical rule is shown by the refreshed list, not added twice.
        if (present) return
        if (JSON.stringify(fresh) !== JSON.stringify(rules)) {
          setStatus({ kind: 'changed' })
          return
        }
        if (fresh.length >= MAX_LOG_RULES) {
          setStatus({ kind: 'full' })
          return
        }
        next = [...fresh, { kind: 'drop', pattern }]
      }
      try {
        await save.mutateAsync(next)
        setStatus({ kind: intent === 'add' ? 'saved' : 'removed' })
      } catch (err) {
        if (err instanceof ApiError && err.status < 500) {
          setStatus({ kind: 'refused', message: err.message })
        } else {
          await verify(intent)
        }
      }
    } finally {
      setBusy(false)
    }
  }

  function statusText(s: Status): string {
    if (s.kind === 'refused' || s.kind === 'readFailed') {
      return t(`drop.status.${s.kind}`, { message: s.message })
    }
    return t(`drop.status.${s.kind}`, { max: MAX_LOG_RULES })
  }

  const loadError = pipeline.error ?? all.error ?? group.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('drop.title')}
      subtitle={t('drop.subtitle')}
      focusBody
    >
      <div className="space-y-3">
        <Alert variant="warning">
          <AlertDescription>
            <p>{t('drop.lost')}</p>
            <p>{t('drop.seenBy')}</p>
            {alerts.error ? <p>{t('drop.alertsUnknown')}</p> : null}
            {logAlerts > 0 ? (
              <p>{t('drop.alerts', { total: logAlerts })}</p>
            ) : null}
          </AlertDescription>
        </Alert>

        <div className="space-y-1">
          <Label htmlFor={inputId}>{t('drop.pattern')}</Label>
          <Input
            id={inputId}
            value={pattern}
            disabled={busy}
            className="font-mono"
            aria-invalid={!!problem || matchesAll}
            onChange={(e) => {
              setPattern(e.target.value)
              setStatus(null)
            }}
          />
          <p className="text-xs text-muted-foreground">
            {t('drop.patternHint')}
          </p>
          {problem ? (
            <p className="text-sm text-destructive">
              {t(`drop.problem.${problem}`)}
            </p>
          ) : null}
        </div>

        {loadError ? (
          <Alert variant="destructive">
            <AlertDescription>
              <p>{t('drop.loadError', { message: loadError.message })}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  void pipeline.refetch()
                  void all.refetch()
                  void group.refetch()
                }}
              >
                {t('drop.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : !loaded || !rules ? (
          <Skeleton className="h-24 w-full" />
        ) : picked.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('drop.noLines')}</p>
        ) : null}
        {current && preview.error ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('preview.error', { message: preview.error.message })}
            </AlertDescription>
          </Alert>
        ) : null}

        <p role="status" aria-live="polite" className="text-sm font-medium">
          {result
            ? t('drop.matched', { matched: going.length, total: picked.length })
            : input && !preview.error
              ? t('preview.loading')
              : ''}
        </p>
        {result ? (
          <div className="space-y-2">
            <p className="text-xs text-muted-foreground">
              {t('drop.loadedOnly')}
            </p>
            {others.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('drop.nothingToCompare')}
              </p>
            ) : null}
            {matchesAll ? (
              <p className="text-sm text-destructive">
                {t('drop.problem.matchesAll')}
              </p>
            ) : noGroupMatch ? (
              <p className="text-sm text-destructive">{t('drop.noMatch')}</p>
            ) : null}
            {othersGoing.length > 0 ? (
              <p className="text-sm text-tone-warning">
                {t('drop.outsideGroup', { total: othersGoing.length })}
              </p>
            ) : null}
            {loud.length > 0 ? (
              <p className="text-sm text-tone-warning">
                {t('drop.loud', { total: loud.length })}
              </p>
            ) : null}
            <Examples
              title={t('drop.going')}
              lines={[...othersGoing, ...going.filter((p) => p.group)].map(
                (p) => p.entry,
              )}
            />
            <Examples
              title={t('drop.staying')}
              lines={staying.map((p) => p.entry)}
            />
          </div>
        ) : null}

        <div role="status" aria-live="polite" className="space-y-1 text-sm">
          {exists ? <p>{t('drop.exists')}</p> : null}
          {status ? <p>{statusText(status)}</p> : null}
        </div>

        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('drop.close')}
          </Button>
          {status?.kind === 'unclear' ? (
            <Button
              type="button"
              disabled={busy}
              onClick={() => {
                void verify(status.intent)
              }}
            >
              {t('drop.checkAgain')}
            </Button>
          ) : exists ? (
            <Button
              type="button"
              variant="destructive"
              disabled={busy}
              onClick={() => {
                void write('remove')
              }}
            >
              {t('drop.remove')}
            </Button>
          ) : (
            <Button
              type="button"
              disabled={!canSave}
              onClick={() => {
                void write('add')
              }}
            >
              {t('drop.save')}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: 7d7b5bde66de
