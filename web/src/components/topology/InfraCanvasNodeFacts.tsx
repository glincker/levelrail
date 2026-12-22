import { useTranslation } from 'react-i18next'
import { describeCron } from '../schedule/scheduleGrid'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import type {
  ProjectTopologyNodeFacts,
  ProjectTopologyNodeKind,
} from '../../types/projectTopology'
import {
  formatDuration,
  formatRate,
  type CanvasNodeFacts,
} from '../../lib/canvasNodeFacts'
import { ClipReveal } from '@/components/ui/ClipReveal'

// Third card line: only facts the API returned, nothing guessed.
export function NodeFactsLine({
  kind,
  facts,
  topo,
}: {
  kind: ProjectTopologyNodeKind
  facts: CanvasNodeFacts
  topo?: ProjectTopologyNodeFacts
}) {
  const { t, i18n } = useTranslation('infraCanvas')
  const parts: string[] = []
  const when = (iso: string) =>
    new Intl.DateTimeFormat(i18n.language, {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    }).format(new Date(iso))
  if (kind === 'app') {
    if (facts.appKind) parts.push(t(`facts.appKind.${facts.appKind}`))
    if (facts.replicas !== undefined)
      parts.push(t('facts.replicas', { count: facts.replicas }))
    if (facts.buildSeconds !== undefined)
      parts.push(t('facts.build', { time: formatDuration(facts.buildSeconds) }))
  } else if (kind === 'database') {
    if (facts.engine)
      parts.push(
        facts.version ? `${facts.engine} ${facts.version}` : facts.engine,
      )
    if (facts.backupSchedule === null) parts.push(t('facts.noBackups'))
    else if (facts.backupSchedule) {
      const c = describeCron(facts.backupSchedule, i18n.language)
      parts.push(
        c.kind === 'daily'
          ? t('facts.backupsDaily', { time: c.time })
          : c.kind === 'days'
            ? t('facts.backupsDays', { days: c.days, time: c.time })
            : t('facts.backups', { schedule: facts.backupSchedule }),
      )
    }
    if (facts.volumeLabel)
      parts.push(t('facts.volume', { name: facts.volumeLabel }))
  } else if (kind === 'domain' && facts.routesTo) {
    parts.push(t('facts.routesTo', { name: facts.routesTo }))
  }
  if ((kind === 'domain' || kind === 'ingress') && topo) {
    if (topo.cert_source) parts.push(t(`facts.certSource.${topo.cert_source}`))
    if (topo.days_left !== undefined)
      parts.push(t('facts.daysLeft', { count: topo.days_left }))
  } else if (kind === 'cron' && topo) {
    if (topo.schedule) parts.push(topo.schedule)
    if (topo.next_run_at)
      parts.push(t('facts.nextRun', { time: when(topo.next_run_at) }))
  } else if (kind === 'pipeline' && topo) {
    if (topo.branch) parts.push(topo.branch)
    if (topo.last_run_at)
      parts.push(t('facts.lastRunAt', { time: when(topo.last_run_at) }))
  }
  const rate = facts.ratePerSec
  if (parts.length === 0 && rate === undefined) return null
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
      {parts.length > 0 ? (
        <span className="min-w-0 truncate">
          <ClipReveal text={parts.join(' · ')} />
          {parts.join(' · ')}
        </span>
      ) : null}
      {rate !== undefined ? (
        <span
          className={cn(
            'ml-auto shrink-0 rounded-full px-1.5 tabular-nums',
            (facts.errorRate ?? 0) > 0
              ? [TONE.danger.soft, TONE.danger.text]
              : 'bg-primary/10 text-primary',
          )}
        >
          {t('facts.rate', { rate: formatRate(rate) })}
        </span>
      ) : null}
    </span>
  )
}

// ref: fb957a31a41e
