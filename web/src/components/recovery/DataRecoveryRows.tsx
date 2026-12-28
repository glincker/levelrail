import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { TruncatedText } from '@/components/ui/TruncatedText'
import type { RehydrateItem, RehydrateReport } from '../../queries/rehydrate'

export interface RowChoices {
  skip: string[]
  overwrite: string[]
}

function itemLabel(it: RehydrateItem): string {
  if (it.kind === 'volume') return `${it.app ?? ''} / ${it.volume ?? ''}`
  return it.database ?? it.id
}

function reasonLabel(
  reason: string,
  t: TFunction<'settings'>,
  td: TFunction<'dataRecovery'>,
): string {
  switch (reason) {
    case 'no_backup':
      return t('rehydrate.reason.no_backup')
    case 'backup_too_old':
      return t('rehydrate.reason.backup_too_old')
    case 'backup_empty':
      return t('rehydrate.reason.backup_empty')
    case 'newest_backup_empty':
      return t('rehydrate.reason.newest_backup_empty')
    case 'already_restored':
      return t('rehydrate.reason.already_restored')
    case 'not_retried':
      return t('rehydrate.reason.not_retried')
    case 'engine_keeps_no_data':
      return t('rehydrate.reason.engine_keeps_no_data')
    case 'volume_has_data':
      return td('hasData')
    case 'low_disk':
      return td('lowDisk')
    case 'skipped_by_user':
      return td('skipped')
    case 'canceled':
      return td('canceledReason')
    case 'not_covered':
      return td('outcome.reason.not_covered')
    default:
      return reason
  }
}

const toggle = (list: string[], id: string, on: boolean) =>
  on ? [...list, id] : list.filter((x) => x !== id)

export function DataRecoveryRows({
  report,
  choices,
  onChoices,
  onRow,
  formatDuration,
}: {
  report: RehydrateReport
  choices: RowChoices
  onChoices: (next: RowChoices) => void
  onRow: (id: string, action: 'retry' | 'skip') => void
  formatDuration: (seconds: number) => string
}) {
  const { t } = useTranslation('settings')
  const { t: td } = useTranslation('dataRecovery')
  const settled = report.mode === 'run' && report.state !== 'running'
  const held = (report.held_apps ?? []).filter((h) => !h.released)
  return (
    <>
      <ul className="divide-y divide-border">
        {report.items.map((it) => {
          const stuck = it.status === 'failed' || it.status === 'blocked'
          return (
            <li
              key={it.id}
              className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm"
            >
              <div className="min-w-0">
                <TruncatedText
                  as="p"
                  text={itemLabel(it)}
                  className="truncate font-medium"
                />
                <p className="text-xs text-muted-foreground">
                  {t(`rehydrate.kind.${it.kind}`)}
                  {it.backup
                    ? ` · ${t('rehydrate.backupAge', { age: formatDuration(it.backup.age_seconds) })}`
                    : ''}
                  {it.reason ? ` · ${reasonLabel(it.reason, t, td)}` : ''}
                  {it.error ? ` · ${it.error}` : ''}
                </p>
              </div>
              <div className="flex flex-wrap items-center gap-3">
                {it.status === 'planned' ? (
                  <label className="flex items-center gap-2 text-xs">
                    <Checkbox
                      checked={!choices.skip.includes(it.id)}
                      onCheckedChange={(on) =>
                        onChoices({
                          ...choices,
                          skip: toggle(choices.skip, it.id, !on),
                        })
                      }
                    />
                    {td('include')}
                  </label>
                ) : null}
                {it.reason === 'volume_has_data' ? (
                  <label className="flex items-center gap-2 text-xs">
                    <Checkbox
                      checked={choices.overwrite.includes(it.id)}
                      onCheckedChange={(on) =>
                        onChoices({
                          ...choices,
                          overwrite: toggle(choices.overwrite, it.id, on),
                        })
                      }
                    />
                    {td('overwrite')}
                  </label>
                ) : null}
                {settled && stuck ? (
                  <>
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() => onRow(it.id, 'retry')}
                    >
                      {td('retry')}
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => onRow(it.id, 'skip')}
                    >
                      {td('skip')}
                    </Button>
                  </>
                ) : null}
                <Badge variant="outline">
                  {t(`rehydrate.itemStatus.${it.status}`)}
                </Badge>
              </div>
            </li>
          )
        })}
      </ul>
      {settled && held.length > 0 ? (
        <ul className="mt-3 space-y-1 text-sm text-muted-foreground">
          {held.map((h) => (
            <li key={h.app}>
              {td('held', { app: h.app, reason: h.reason ?? '' })}
            </li>
          ))}
        </ul>
      ) : null}
    </>
  )
}

// ref: 1ad965daabf5
