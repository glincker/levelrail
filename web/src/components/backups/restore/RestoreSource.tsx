import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatBytes, formatDate } from '../../../lib/format'
import type { BackupHistoryRecord } from '../../../types/backupHistory'
import type { CoverageRow } from '../../../types/backupCoverage'
import { rowKey, rowLabel } from '../coverageHelpers'
import { ResourceLogo } from '../today/ResourceLogo'
import { hasBackup, type BackupDayGroup } from './restoreModel'

export function RestoreWhat({
  rows,
  onPick,
}: {
  rows: CoverageRow[]
  onPick: (row: CoverageRow) => void
}) {
  const { t } = useTranslation('backupsToday')
  const [query, setQuery] = useState('')
  const restorable = rows.filter(hasBackup)
  const shown = restorable.filter((r) =>
    rowLabel(r).toLowerCase().includes(query.trim().toLowerCase()),
  )
  if (restorable.length === 0) {
    return <p className="text-sm">{t('restore.nothing')}</p>
  }
  return (
    <div className="space-y-2">
      <Input
        type="search"
        aria-label={t('restore.search')}
        placeholder={t('restore.search')}
        value={query}
        onChange={(event) => {
          setQuery(event.target.value)
        }}
      />
      <ul className="grid max-h-80 gap-1 overflow-y-auto sm:grid-cols-2">
        {shown.map((row) => (
          <li key={rowKey(row)}>
            <Button
              type="button"
              variant="outline"
              className="h-auto w-full justify-start gap-2 py-2"
              onClick={() => {
                onPick(row)
              }}
            >
              <ResourceLogo row={row} />
              <span className="min-w-0 break-all text-left">
                {rowLabel(row)}
              </span>
            </Button>
          </li>
        ))}
      </ul>
    </div>
  )
}

export function RestoreWhen({
  groups,
  selected,
  onSelect,
}: {
  groups: BackupDayGroup[]
  selected: BackupHistoryRecord
  onSelect: (id: string) => void
}) {
  const { t } = useTranslation('backupsToday')
  const group =
    groups.find((g) => g.backups.some((b) => b.id === selected.id)) ?? groups[0]
  return (
    <fieldset className="space-y-2">
      <legend className="mb-1 text-sm font-medium">{t('restore.when')}</legend>
      <div className="flex gap-1 overflow-x-auto pb-1">
        {groups.map((g) => (
          <Button
            key={g.day}
            type="button"
            size="sm"
            variant={g === group ? 'secondary' : 'ghost'}
            aria-pressed={g === group}
            onClick={() => {
              const first = g.backups[0]
              if (first) onSelect(first.id)
            }}
          >
            {g.day.slice(5)}
          </Button>
        ))}
      </div>
      <div className="flex max-h-24 flex-wrap gap-1 overflow-y-auto">
        {group?.backups.map((b) => (
          <Button
            key={b.id}
            type="button"
            size="sm"
            variant={b.id === selected.id ? 'secondary' : 'outline'}
            aria-pressed={b.id === selected.id}
            onClick={() => {
              onSelect(b.id)
            }}
          >
            {formatDate(b.started_at, '-')}
            {b.size_bytes === undefined
              ? null
              : ` · ${formatBytes(b.size_bytes)}`}
          </Button>
        ))}
      </div>
    </fieldset>
  )
}

// ref: 8471757dc5c9
