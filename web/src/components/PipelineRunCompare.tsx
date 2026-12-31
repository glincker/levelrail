import type { TFunction } from 'i18next'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { usePipelineRun } from '../queries/pipelines'
import { formatDuration } from '../lib/pipelineStatus'
import { compareJobs, type JobChange } from '../lib/pipelineRunCompare'
import type { PipelineJob, PipelineRun } from '../types/pipelines'

const SLOWER = {
  percent: Number(import.meta.env.VITE_PIPELINE_SLOWER_PCT) || 20,
  seconds: Number(import.meta.env.VITE_PIPELINE_SLOWER_MIN_SECONDS) || 10,
}

const VARIANT: Record<
  JobChange,
  'destructive' | 'warning' | 'success' | 'muted'
> = {
  newFailure: 'destructive',
  slower: 'warning',
  fixed: 'success',
  added: 'muted',
  removed: 'muted',
  same: 'muted',
}

function olderOf(runs: PipelineRun[], run?: PipelineRun): PipelineRun[] {
  if (!run) return []
  return runs.filter(
    (r) => r.pipeline_id === run.pipeline_id && r.number < run.number,
  )
}

function jobCell(t: TFunction, job?: PipelineJob): string {
  if (!job) return '-'
  const time = formatDuration(job.started_at, job.finished_at)
  return time
    ? `${t(`status.${job.status}`)}, ${time}`
    : t(`status.${job.status}`)
}

function deltaText(base?: number, next?: number): string {
  if (base === undefined || next === undefined) return '-'
  const d = next - base
  return `${d > 0 ? '+' : ''}${d}s`
}

function CompareTable({
  appName,
  baseId,
  nextId,
}: Readonly<{ appName: string; baseId: string; nextId: string }>) {
  const { t } = useTranslation('pipelines')
  const base = usePipelineRun(appName, baseId)
  const next = usePipelineRun(appName, nextId)
  const error = base.error ?? next.error
  if (error) {
    return (
      <p role="alert" className="text-sm text-tone-danger">
        {error.message}
      </p>
    )
  }
  if (!base.data || !next.data) return <Skeleton className="h-16 w-full" />
  const rows = compareJobs(base.data.jobs ?? [], next.data.jobs ?? [], SLOWER)
  const failures = rows.filter((r) => r.change === 'newFailure').length
  const slower = rows.filter((r) => r.change === 'slower').length
  return (
    <div className="space-y-2">
      <p role="status" className="text-sm text-muted-foreground">
        {failures + slower === 0
          ? t('compare.steady')
          : `${t('compare.newFailures', { count: failures })}, ${t('compare.slowerJobs', { count: slower })}`}
      </p>
      <div className="overflow-x-auto">
        <Table aria-label={t('compare.title')}>
          <TableHeader>
            <TableRow>
              <TableHead>{t('compare.job')}</TableHead>
              <TableHead>#{base.data.number}</TableHead>
              <TableHead>#{next.data.number}</TableHead>
              <TableHead>{t('compare.delta')}</TableHead>
              <TableHead>{t('compare.change')}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((r) => (
              <TableRow key={r.key}>
                <TableCell className="font-mono text-xs">{r.key}</TableCell>
                <TableCell className="text-xs">{jobCell(t, r.base)}</TableCell>
                <TableCell className="text-xs">{jobCell(t, r.next)}</TableCell>
                <TableCell className="text-xs tabular-nums">
                  {deltaText(r.baseSeconds, r.nextSeconds)}
                </TableCell>
                <TableCell>
                  <Badge variant={VARIANT[r.change]}>
                    {t(`compare.kind.${r.change}`)}
                  </Badge>
                  {r.change === 'newFailure' && r.failedStep ? (
                    <span className="ml-2 text-xs text-muted-foreground">
                      {t('compare.failedStep', { step: r.failedStep })}
                    </span>
                  ) : null}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}

export function PipelineRunCompare({
  appName,
  runs,
}: Readonly<{ appName: string; runs: PipelineRun[] }>) {
  const { t } = useTranslation('pipelines')
  const [nextPick, setNextPick] = useState('')
  const [basePick, setBasePick] = useState('')
  const comparable = runs.filter((r) => olderOf(runs, r).length > 0)
  const next = comparable.find((r) => r.id === nextPick) ?? comparable[0]
  const older = olderOf(runs, next).sort((a, b) => b.number - a.number)
  const base = older.find((r) => r.id === basePick) ?? older[0]
  if (!next || !base) return null
  const option = (r: PipelineRun) => (
    <option key={r.id} value={r.id}>
      {r.pipeline_name} #{r.number} ({t(`status.${r.status}`)})
    </option>
  )
  return (
    <section
      aria-label={t('compare.title')}
      className="space-y-3 rounded-lg border border-border p-3"
    >
      <div className="flex flex-wrap items-center gap-3">
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          {t('compare.base')}
          <NativeSelect
            value={base.id}
            onChange={(e) => setBasePick(e.target.value)}
          >
            {older.map(option)}
          </NativeSelect>
        </label>
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          {t('compare.next')}
          <NativeSelect
            value={next.id}
            onChange={(e) => {
              setNextPick(e.target.value)
              setBasePick('')
            }}
          >
            {comparable.map(option)}
          </NativeSelect>
        </label>
      </div>
      <CompareTable appName={appName} baseId={base.id} nextId={next.id} />
    </section>
  )
}
