import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatBytes } from '../../lib/format'
import {
  useMemoryPlan,
  useSetMemoryLimits,
  type MemoryLimitResult,
  type MemoryPlanApp,
  type MemoryPlanServer,
} from '../../queries/fleetMemory'
import { AppLink } from './AppLink'

const MIB = 1024 * 1024
const HOUR_SECONDS = 3600

interface Draft {
  // MiB as typed; missing means the suggestion is untouched.
  value?: string
  ticked?: boolean
}

interface Choice {
  app: MemoryPlanApp
  text: string
  bytes: number
  ticked: boolean
  tooLow: boolean
}

function toChoice(app: MemoryPlanApp, draft: Draft = {}): Choice {
  const suggested = app.suggested_bytes ?? 0
  const text = draft.value ?? (suggested > 0 ? String(suggested / MIB) : '')
  const mib = Number(text)
  const bytes = text && Number.isInteger(mib) && mib > 0 ? mib * MIB : 0
  return {
    app,
    text,
    bytes,
    // Only a value backed by enough history starts ticked.
    ticked: draft.ticked ?? (suggested > 0 && app.confidence !== 'low'),
    tooLow: text !== '' && bytes < app.minimum_bytes,
  }
}

function ServerBar({
  server,
  added,
}: Readonly<{ server: MemoryPlanServer; added: number }>) {
  const { t } = useTranslation('fleetAudit')
  const planned = server.limit_bytes + added
  const name = server.name
  const used = planned > 0 ? formatBytes(planned) : '0'
  if (server.memory_bytes <= 0) {
    return (
      <p className="text-xs text-muted-foreground">
        {t('memory.serverUnknown', { name, used })}
      </p>
    )
  }
  const text = t('memory.server', {
    name,
    used,
    total: formatBytes(server.memory_bytes),
  })
  return (
    <div className="space-y-1">
      <p className="text-xs text-muted-foreground tabular-nums">{text}</p>
      <Progress
        value={Math.min(100, (planned / server.memory_bytes) * 100)}
        aria-label={text}
      />
      {planned > server.memory_bytes ? (
        <p className="text-xs text-destructive">{t('memory.over')}</p>
      ) : null}
    </div>
  )
}

function Usage({ app }: Readonly<{ app: MemoryPlanApp }>) {
  const { t } = useTranslation('fleetAudit')
  if (app.samples === 0) return <>{t('memory.noHistory')}</>
  return (
    <>
      <p className="tabular-nums">
        {t('memory.usage', {
          p95: formatBytes(app.p95_bytes),
          p99: formatBytes(app.p99_bytes),
          peak: formatBytes(app.peak_bytes),
        })}
      </p>
      <p className="text-xs">
        {t('memory.history', {
          hours: Math.round(app.history_seconds / HOUR_SECONDS),
        })}
        {app.confidence ? ` ${t(`memory.confidence.${app.confidence}`)}` : null}
      </p>
    </>
  )
}

function Outcome({ result }: Readonly<{ result: MemoryLimitResult }>) {
  const { t } = useTranslation('fleetAudit')
  if (result.status === 'applied') {
    if (result.applied_live) return t('memory.live')
    return result.applied_replicas > 0
      ? t('memory.partial', {
          applied: result.applied_replicas,
          total: result.replicas,
        })
      : t('memory.later')
  }
  const status = t(`memory.status.${result.status}`)
  return result.message ? `${status}: ${result.message}` : status
}

export function BulkMemoryDialog({
  onClose,
}: Readonly<{ onClose: () => void }>) {
  const { t } = useTranslation('fleetAudit')
  const plan = useMemoryPlan()
  const save = useSetMemoryLimits()
  const [drafts, setDrafts] = useState<Record<string, Draft>>({})
  const [results, setResults] = useState<Record<string, MemoryLimitResult>>({})

  const choices = (plan.data?.apps ?? []).map((a) =>
    toChoice(a, drafts[a.name]),
  )
  const done = (name: string) => results[name]?.status === 'applied'
  const selected = choices.filter(
    (c) =>
      c.app.editable &&
      c.ticked &&
      c.bytes > 0 &&
      !c.tooLow &&
      !done(c.app.name),
  )
  const addedOn = (server: string) =>
    choices
      .filter(
        (c) =>
          c.app.server_id === server &&
          (selected.includes(c) || done(c.app.name)),
      )
      .reduce((sum, c) => sum + c.bytes * c.app.replicas, 0)

  const change = (name: string, draft: Draft) =>
    setDrafts((prev) => ({ ...prev, [name]: { ...prev[name], ...draft } }))

  const apply = () =>
    save.mutate(
      selected.map((c) => ({ name: c.app.name, memory_bytes: c.bytes })),
      {
        onSuccess: (res) =>
          setResults((prev) => ({
            ...prev,
            ...Object.fromEntries(res.results.map((r) => [r.name, r])),
          })),
      },
    )

  return (
    <ModalShell
      open
      size="xl"
      keepOpenOnOutsidePress
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      title={t('memory.open')}
      subtitle={t('memory.reason')}
    >
      {plan.isPending ? (
        <div className="space-y-2" role="status">
          <p className="text-muted-foreground">{t('memory.loading')}</p>
          <Skeleton className="h-24 w-full" />
        </div>
      ) : null}
      {plan.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('memory.loadError')}
        </p>
      ) : null}
      {plan.data ? (
        <div className="space-y-4">
          <p className="text-sm text-muted-foreground">
            {plan.data.telemetry_off
              ? t('memory.telemetryOff')
              : t('memory.window', {
                  hours: Math.round(plan.data.window_seconds / HOUR_SECONDS),
                })}
          </p>
          {plan.data.servers?.map((s) => (
            <ServerBar key={s.id} server={s} added={addedOn(s.id)} />
          ))}
          <Table density="compact">
            <TableHeader>
              <TableRow>
                <TableHead>{t('bulk.app')}</TableHead>
                <TableHead>{t('memory.used')}</TableHead>
                <TableHead>{t('bulk.now')}</TableHead>
                <TableHead>{t('memory.next')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {choices.map((c) => {
                const { app } = c
                const result = results[app.name]
                const locked = save.isPending || done(app.name)
                return (
                  <TableRow key={app.name}>
                    <TableCell>
                      <AppLink name={app.name} />
                      {app.replicas > 1 ? (
                        <p className="text-xs text-muted-foreground">
                          {t('memory.replicas', { n: app.replicas })}
                        </p>
                      ) : null}
                    </TableCell>
                    <TableCell className="text-muted-foreground">
                      <Usage app={app} />
                    </TableCell>
                    <TableCell className="text-muted-foreground">
                      {t('memory.none')}
                    </TableCell>
                    <TableCell className="whitespace-normal">
                      {app.editable ? (
                        <div className="flex items-center gap-2">
                          <Checkbox
                            checked={c.ticked && c.bytes > 0}
                            disabled={locked || c.bytes === 0}
                            onCheckedChange={(on) =>
                              change(app.name, { ticked: on })
                            }
                            aria-label={t('memory.tick', { app: app.name })}
                          />
                          <Input
                            type="number"
                            inputMode="numeric"
                            min={1}
                            className="w-28"
                            value={c.text}
                            disabled={locked}
                            aria-invalid={c.tooLow || undefined}
                            aria-label={t('memory.value', { app: app.name })}
                            onChange={(e) =>
                              change(app.name, {
                                value: e.target.value,
                                ticked: true,
                              })
                            }
                          />
                          <span className="text-xs text-muted-foreground">
                            {t('memory.unit')}
                          </span>
                        </div>
                      ) : null}
                      {c.tooLow && app.editable ? (
                        <p className="text-xs text-destructive">
                          {t('memory.tooLow', {
                            floor: `${String(Math.ceil(app.minimum_bytes / MIB))} ${t('memory.unit')}`,
                          })}
                        </p>
                      ) : null}
                      {app.code ? (
                        <p className="text-xs text-muted-foreground">
                          {t(`memory.code.${app.code}`)}{' '}
                          {app.stack ? <AppLink name={app.stack} /> : null}
                        </p>
                      ) : null}
                      {result ? (
                        <p role="status" className="text-xs">
                          <Outcome result={result} />
                        </p>
                      ) : null}
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
          {save.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {save.error.message}
            </p>
          ) : null}
        </div>
      ) : null}
      <ModalFooter status={t('memory.effect')}>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('memory.close')}
        </Button>
        <Button
          type="button"
          disabled={selected.length === 0 || save.isPending}
          onClick={apply}
        >
          {t('memory.apply', { n: selected.length })}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: f1c794153698
