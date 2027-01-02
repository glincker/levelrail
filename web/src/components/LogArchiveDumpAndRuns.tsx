import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { LoadError } from '@/components/LoadError'
import { Skeleton } from '@/components/ui/skeleton'
import { Field, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useLogArchiveRuns, useStartLogArchiveDump } from '../queries/storage'
import type { LogArchiveRun, StorageDestination } from '../types/storage'
import { formatDateTime } from '@/lib/formatDate'
import { formatSize } from '@/lib/format'

function toLocalInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function RunRow({ run }: { run: LogArchiveRun }) {
  const { t } = useTranslation('storage')
  const variant =
    run.status === 'failed'
      ? 'destructive'
      : run.status === 'running'
        ? 'warning'
        : 'success'
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 border-b border-border py-2 text-sm last:border-b-0">
      <Badge variant={variant}>{run.status}</Badge>
      <span className="text-muted-foreground">{run.kind}</span>
      <span className="text-foreground">
        {run.app_name === '' ? t('archiveRuns.allApps') : run.app_name}
      </span>
      <span className="text-muted-foreground">
        {t('archiveRuns.summary', {
          lines: run.lines,
          objects: run.objects,
          size: formatSize(run.bytes),
        })}
      </span>
      <span className="text-xs text-muted-foreground">
        {formatDateTime(new Date(run.started_at))}
      </span>
      {run.error ? (
        <span className="w-full text-xs text-destructive">{run.error}</span>
      ) : null}
    </li>
  )
}

const RUNS_SHOWN = 8

// Manual "dump now" for a time range plus the recent run history.
export function LogArchiveDumpAndRuns({
  appName,
  destinations,
  defaultTarget,
}: {
  appName: string
  destinations: StorageDestination[]
  defaultTarget: string
}) {
  const [showAll, setShowAll] = useState(false)
  const { t } = useTranslation('storage')
  const [target, setTarget] = useState(defaultTarget)
  const [from, setFrom] = useState(() =>
    toLocalInput(new Date(Date.now() - 24 * 3600 * 1000)),
  )
  const [to, setTo] = useState(() => toLocalInput(new Date()))
  const dump = useStartLogArchiveDump(appName)
  const runs = useLogArchiveRuns(appName)
  const valid = target !== '' && from !== '' && to !== '' && from < to

  return (
    <section aria-labelledby={`archive-dump-${appName}`} className="space-y-3">
      <h2
        id={`archive-dump-${appName}`}
        className="flex items-center gap-2 text-sm font-semibold text-foreground"
      >
        <RestoreGlassIcon className="size-5" aria-hidden="true" />
        {t('archiveRuns.heading')}
      </h2>
      <form
        className="grid gap-3 sm:grid-cols-4 sm:items-end"
        onSubmit={(e) => {
          e.preventDefault()
          if (!valid) return
          dump.mutate(
            {
              app_name: appName,
              target_id: target,
              from: new Date(from).toISOString(),
              to: new Date(to).toISOString(),
            },
            {
              onSuccess: () => {
                toast.add({ title: t('archiveRuns.started'), type: 'success' })
              },
            },
          )
        }}
      >
        <Field>
          <FieldLabel htmlFor={`dump-target-${appName}`}>
            {t('archiveRuns.destination')}
          </FieldLabel>
          <Select
            value={target}
            onValueChange={(v) => {
              if (v !== null) setTarget(v)
            }}
          >
            <SelectTrigger id={`dump-target-${appName}`} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {destinations.map((d) => (
                <SelectItem key={d.id} value={d.id}>
                  {d.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor={`dump-from-${appName}`}>
            {t('archiveRuns.from')}
          </FieldLabel>
          <Input
            id={`dump-from-${appName}`}
            type="datetime-local"
            value={from}
            onChange={(e) => {
              setFrom(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor={`dump-to-${appName}`}>
            {t('archiveRuns.to')}
          </FieldLabel>
          <Input
            id={`dump-to-${appName}`}
            type="datetime-local"
            value={to}
            onChange={(e) => {
              setTo(e.target.value)
            }}
          />
        </Field>
        <Button type="submit" disabled={!valid || dump.isPending}>
          {dump.isPending
            ? t('archiveRuns.starting')
            : t('archiveRuns.dumpNow')}
        </Button>
      </form>
      {dump.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {dump.error.message}
        </p>
      ) : null}
      {runs.isError && !runs.data ? (
        <LoadError error={runs.error} onRetry={() => void runs.refetch()} />
      ) : !runs.data ? (
        <Skeleton className="h-10 w-full" />
      ) : runs.data.length > 0 ? (
        <>
          <ul aria-label={t('archiveRuns.recent')}>
            {(showAll ? runs.data : runs.data.slice(0, RUNS_SHOWN)).map((r) => (
              <RunRow key={r.id} run={r} />
            ))}
          </ul>
          {runs.data.length > RUNS_SHOWN ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-expanded={showAll}
              onClick={() => setShowAll((v) => !v)}
            >
              {showAll
                ? t('archiveRuns.showFewer')
                : t('archiveRuns.showAll', { n: runs.data.length })}
            </Button>
          ) : null}
        </>
      ) : (
        <p className="text-sm text-muted-foreground">{t('archiveRuns.none')}</p>
      )}
    </section>
  )
}
