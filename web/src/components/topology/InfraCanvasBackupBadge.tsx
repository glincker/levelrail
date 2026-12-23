import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArchiveGlassIcon, CircleAlertGlassIcon } from '@thesvg/ui-react'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { COARSE_HIT_Y } from '../../lib/canvasHitArea'
import { ageParts, backupState } from '../../lib/canvasBackupState'
import type { CanvasLod } from '../../lib/infraCanvasLayout'
import { NODE_PARAM, formatNode } from '../../lib/viewContext'
import { useBackupHealth } from '../../queries/backupProtection'
import type { ProjectTopologyNode } from '../../types/projectTopology'
import { SHEET_PARAM } from '../canvasShell/resourceSheetTabs'

interface Props {
  node: ProjectTopologyNode
  lod: CanvasLod
  className?: string
}

// Reuses the shared backup health query, so no extra request per card.
export function InfraCanvasBackupBadge({ node, lod, className }: Props) {
  const { t, i18n } = useTranslation('infraCanvas')
  const health = useBackupHealth()
  if (node.kind !== 'database' || node.draft || node.removed) return null
  if (lod !== 'full' || !health.data) return null
  const row = health.data.resources.find(
    (r) => r.kind === 'database' && r.resource_name === node.label,
  )
  const nowMs = health.dataUpdatedAt
  const state = backupState(row, nowMs)
  const stamp = (iso: string) =>
    new Intl.DateTimeFormat(i18n.language, {
      dateStyle: 'medium',
      timeStyle: 'short',
    }).format(new Date(iso))
  const age = (iso: string) => {
    const { value, unit } = ageParts(Math.max(0, nowMs - Date.parse(iso)))
    return new Intl.NumberFormat(i18n.language, {
      style: 'unit',
      unit,
      unitDisplay: 'narrow',
    }).format(value)
  }
  const text =
    state.kind === 'none'
      ? t('backup.none')
      : state.kind === 'failed'
        ? t('backup.failed')
        : t('backup.age', { age: age(state.at ?? '') })
  const tip = [
    row?.last_backup
      ? t('backup.tipLast', { time: stamp(row.last_backup.at) })
      : t('backup.none'),
    row?.schedule
      ? t('backup.tipSchedule', { schedule: row.schedule })
      : t('backup.tipNoSchedule'),
    row?.last_attempt
      ? t('backup.tipResult', {
          result: t(
            row.last_attempt.status === 'failed'
              ? 'backup.resultFailed'
              : 'backup.resultOk',
          ),
        })
      : null,
    row?.last_verified_restore
      ? t('backup.tipVerified', { time: stamp(row.last_verified_restore.at) })
      : t('backup.tipNotVerified'),
  ]
    .filter(Boolean)
    .join(', ')
  const Icon =
    state.tone === 'success' ? ArchiveGlassIcon : CircleAlertGlassIcon
  return (
    <Link
      to="."
      search={(prev: Record<string, unknown>) => ({
        ...prev,
        [NODE_PARAM]: formatNode({ kind: 'database', name: node.label }),
        [SHEET_PARAM]: 'backups',
      })}
      aria-label={t('backup.open', { name: node.label, detail: text })}
      title={tip}
      onPointerDown={(e) => e.stopPropagation()}
      className={cn(
        'flex items-center gap-1 rounded-full border px-1.5 text-xs font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        TONE[state.tone].soft,
        TONE[state.tone].border,
        TONE[state.tone].text,
        COARSE_HIT_Y,
        className,
      )}
    >
      <Icon className="size-3" aria-hidden="true" />
      <span>{text}</span>
    </Link>
  )
}

// ref: 97571a5b745d
