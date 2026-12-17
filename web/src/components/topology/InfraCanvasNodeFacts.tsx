import { useTranslation } from 'react-i18next'
import { describeCron } from '../schedule/scheduleGrid'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'
import type { ProjectTopologyNodeKind } from '../../types/projectTopology'
import {
  formatDuration,
  formatRate,
  type CanvasNodeFacts,
} from '../../lib/canvasNodeFacts'

// Third card line: only facts the API returned, nothing guessed.
export function NodeFactsLine({
  kind,
  facts,
}: {
  kind: ProjectTopologyNodeKind
  facts: CanvasNodeFacts
}) {
  const { t, i18n } = useTranslation('infraCanvas')
  const parts: string[] = []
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
  const rate = facts.ratePerSec
  if (parts.length === 0 && rate === undefined) return null
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
      {parts.length > 0 ? (
        <span className="line-clamp-2 min-w-0 whitespace-normal leading-tight">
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
