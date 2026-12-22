import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  ArrowRightGlassIcon,
  ChevronDownGlassIcon,
  ChevronUpGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { StatusPill } from '@/components/kit'
import { TONE } from '@/components/kit/tone'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { cn } from '@/lib/utils'
import { formatDurationMs } from '../../lib/deployDuration'
import { doneStages, isLive, runNode, statusTone } from '../../lib/hubView'
import { HubJobActions } from './HubJobActions'
import { HubRunActions } from './HubRunActions'
import type { HubCacheState, HubNode, HubRun } from '../../queries/hub'
import { TruncatedText } from '@/components/ui/TruncatedText'

const CACHE_TONE: Record<HubCacheState, string> = {
  hit: 'border-tone-success-border bg-tone-success-soft text-tone-success',
  partial: 'border-tone-warning-border bg-tone-warning-soft text-tone-warning',
  miss: 'border-border bg-muted text-muted-foreground',
  unknown: 'border-dashed border-border bg-transparent text-muted-foreground',
}

const CACHE_ORDER: HubCacheState[] = ['hit', 'partial', 'miss', 'unknown']

function StageBar({ run }: Readonly<{ run: HubRun }>) {
  const { t } = useTranslation('hub')
  const stages = run.stages ?? []
  if (stages.length === 0) {
    return (
      <span className="text-xs text-muted-foreground">{t('noStages')}</span>
    )
  }
  const done = doneStages(stages)
  return (
    <span
      role="img"
      aria-label={t('stageProgress', { done, total: stages.length })}
      className="flex min-w-16 flex-1 items-center gap-0.5"
    >
      {stages.map((s) => (
        <span
          key={s.key}
          title={`${s.name}: ${t(`status.${s.status}`, { defaultValue: s.status })}`}
          className={cn(
            'h-1.5 min-w-1 flex-1 rounded-full',
            TONE[statusTone(s.status)].solid,
            isLive(s.status) && 'motion-safe:animate-pulse',
          )}
        />
      ))}
    </span>
  )
}

function CacheChips({ run }: Readonly<{ run: HubRun }>) {
  const { t } = useTranslation('hub')
  const counts = new Map<HubCacheState, number>()
  for (const s of run.stages ?? []) {
    counts.set(s.cache.state, (counts.get(s.cache.state) ?? 0) + 1)
  }
  return (
    <>
      {CACHE_ORDER.filter((k) => counts.has(k)).map((k) => (
        <span
          key={k}
          data-testid="hub-cache-chip"
          data-kind={k}
          className={cn(
            'inline-flex items-center rounded border px-1.5 py-0.5 text-xs',
            CACHE_TONE[k],
          )}
        >
          {t(`cache.${k}`, { count: counts.get(k) })}
        </span>
      ))}
    </>
  )
}

function RunLink({
  run,
  children,
}: Readonly<{ run: HubRun; children: React.ReactNode }>) {
  const className =
    'inline-flex min-w-0 items-center gap-1 rounded text-sm font-medium hover:underline focus-visible:ring-2 focus-visible:ring-ring'
  if (run.kind === 'deploy') {
    return (
      <Link
        to="/apps/$name/deploys/$deployId/logs"
        params={{ name: run.app, deployId: run.id }}
        className={className}
      >
        {children}
      </Link>
    )
  }
  return (
    <Link
      to="/apps/$name/pipelines/runs/$runId"
      params={{ name: run.app, runId: run.id }}
      className={className}
    >
      {children}
    </Link>
  )
}

export function HubRunRow({
  run,
  nodes,
}: Readonly<{ run: HubRun; nodes: ReadonlyMap<string, HubNode> }>) {
  const { t } = useTranslation('hub')
  const [jobsOpen, setJobsOpen] = useState(false)
  const jobCount = run.kind === 'pipeline' ? (run.stages ?? []).length : 0
  const placed = runNode(run)
  const nodeName = placed ? (nodes.get(placed.id)?.name ?? placed.id) : null
  const duration =
    run.duration_ms > 0 ? formatDurationMs(run.duration_ms) : null
  return (
    <li
      data-testid="hub-run"
      className="flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-border px-3 py-2 last:border-b-0"
    >
      <StatusPill
        size="sm"
        tone={statusTone(run.status)}
        live={isLive(run.status)}
        label={t(`status.${run.status}`, { defaultValue: run.status })}
        title={run.reason}
      />
      <RunLink run={run}>
        <TruncatedText as="span" text={run.app} className="truncate" />
        {run.name ? (
          <TruncatedText
            as="span"
            text={run.name}
            className="truncate text-muted-foreground"
          />
        ) : null}
        <ArrowRightGlassIcon className="size-3.5 shrink-0" aria-hidden="true" />
        <span className="sr-only">{t('openRun')}</span>
      </RunLink>
      <Badge variant="outline">{t(`kind.${run.kind}`)}</Badge>
      <StageBar run={run} />
      <span className="flex flex-wrap items-center gap-1">
        <CacheChips run={run} />
      </span>
      {nodeName ? (
        <span
          className="text-xs text-muted-foreground"
          title={placed?.why || undefined}
        >
          {t('ranOn', { node: nodeName })}
        </span>
      ) : null}
      <span className="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
        {duration ? <span>{duration}</span> : null}
        {run.started_at ? <RelativeTime at={run.started_at} live /> : null}
        <HubRunActions run={run} />
      </span>
      {jobCount > 0 ? (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-expanded={jobsOpen}
          onClick={() => {
            setJobsOpen((o) => !o)
          }}
        >
          {t('jobs.toggle', { count: jobCount })}
          {jobsOpen ? (
            <ChevronUpGlassIcon size="1.2em" aria-hidden="true" />
          ) : (
            <ChevronDownGlassIcon size="1.2em" aria-hidden="true" />
          )}
          <span className="sr-only">{run.app}</span>
        </Button>
      ) : null}
      {jobsOpen && jobCount > 0 ? <HubJobActions run={run} /> : null}
    </li>
  )
}
