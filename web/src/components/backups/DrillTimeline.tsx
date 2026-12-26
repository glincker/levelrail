import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { LoadError } from '@/components/LoadError'
import { cn } from '@/lib/utils'
import { downloadCsv } from '../../lib/csvExport'
import { formatDate } from '../../lib/format'
import {
  fetchBackupDrills,
  useBackupDrills,
} from '../../queries/backupProtection'
import { useFixForCheck } from '../../queries/fixit'
import { FixAction } from '../fixit/FixAction'
import { CancelRunButton } from './CancelRunButton'
import type { BackupDrill } from '../../types/backupProtection'

const COLLAPSED_COUNT = 4
// The list route's maximum, so an export holds more than the card shows.
const EXPORT_LIMIT = 500

function resourceName(d: BackupDrill): string {
  return d.resource_kind === 'volume'
    ? `${d.service_name ?? ''}/${d.volume_name ?? ''}`
    : (d.database_name ?? '')
}

const DOT: Record<BackupDrill['status'], string> = {
  passed: 'bg-tone-success-solid',
  failed: 'bg-tone-danger-solid',
  running: 'bg-tone-info-solid',
  canceled: 'bg-muted-foreground',
}

// Column names are fixed English so audit tooling can rely on them.
function drillRows(drills: BackupDrill[]): string[][] {
  return [
    [
      'resource',
      'kind',
      'trigger',
      'status',
      'content_ok',
      'stage',
      'started_at',
      'finished_at',
      'duration_ms',
      'bytes',
      'backup_id',
      'error',
    ],
    ...drills.map((d) => [
      resourceName(d),
      d.resource_kind,
      d.trigger,
      d.status,
      String(d.content_ok),
      d.stage,
      d.started_at,
      d.finished_at ?? '',
      String(d.duration_ms),
      String(d.bytes),
      d.backup_id,
      d.error ?? '',
    ]),
  ]
}

/** DrillTimeline is the small restore-drill history card: the latest drills, collapsed by default. */
export function DrillTimeline() {
  const { t } = useTranslation('backups')
  const drills = useBackupDrills({ limit: 25 })
  const drillFix = useFixForCheck('backup_drill')
  const [expanded, setExpanded] = useState(false)
  const [exporting, setExporting] = useState(false)
  const all = drills.data ?? []
  const shown = expanded ? all : all.slice(0, COLLAPSED_COUNT)

  async function exportCsv() {
    setExporting(true)
    try {
      const history = await fetchBackupDrills({ limit: EXPORT_LIMIT })
      downloadCsv('restore-drills.csv', drillRows(history))
    } catch (err) {
      toast.add({
        title: t('drills.exportFailed'),
        description: err instanceof Error ? err.message : undefined,
        type: 'error',
      })
    } finally {
      setExporting(false)
    }
  }

  return (
    <section
      className="space-y-3 rounded-lg border border-border p-4"
      aria-labelledby="drill-timeline-title"
    >
      <div>
        <h2 id="drill-timeline-title" className="text-base font-medium">
          {t('drills.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t('drills.shortDescription')}
        </p>
      </div>
      {all.length > 0 ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={exporting}
          onClick={() => {
            void exportCsv()
          }}
        >
          {exporting ? t('drills.exporting') : t('drills.exportCsv')}
        </Button>
      ) : null}
      {drillFix ? <FixAction fix={drillFix} /> : null}
      {drills.isError ? (
        <LoadError error={drills.error} onRetry={() => void drills.refetch()} />
      ) : all.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('drills.empty')}</p>
      ) : (
        <>
          <ol className="space-y-2">
            {shown.map((d) => (
              <li key={d.id} className="flex items-start gap-2 text-sm">
                <span
                  aria-hidden="true"
                  className={cn(
                    'mt-1.5 size-2 shrink-0 rounded-full',
                    DOT[d.status],
                  )}
                />
                <div className="min-w-0">
                  <p className="truncate">
                    <span className="font-medium">{resourceName(d)}</span>{' '}
                    <span className="text-muted-foreground">
                      {t(
                        d.status === 'passed' && !d.content_ok
                          ? 'drills.status.unverified'
                          : `drills.status.${d.status}`,
                      )}
                    </span>
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {formatDate(d.started_at, '-')}
                    {' · '}
                    {t(`drills.trigger.${d.trigger}`)}
                    {d.status === 'failed' && d.error
                      ? ` · ${t('drills.stage', { stage: d.stage })}: ${d.error}`
                      : ''}
                  </p>
                </div>
                {d.status === 'running' ? (
                  <div className="ml-auto shrink-0">
                    <CancelRunButton kind="drill" id={d.id} />
                  </div>
                ) : null}
              </li>
            ))}
          </ol>
          {all.length > COLLAPSED_COUNT ? (
            <button
              type="button"
              className="text-sm text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
              onClick={() => {
                setExpanded((v) => !v)
              }}
            >
              {expanded
                ? t('drills.showLess')
                : t('drills.showAll', { count: all.length })}
            </button>
          ) : null}
        </>
      )}
    </section>
  )
}
