import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { alertHistoryRows } from '@/lib/alertHistory'
import { downloadCsv } from '@/lib/csvExport'
import type { AlertHistoryEntry } from '../types/alertNoise'

const COLUMNS = [
  'time',
  'rule',
  'kind',
  'app',
  'node',
  'event',
  'outcome',
  'detail',
] as const

export function AlertHistoryTools({
  query,
  onQueryChange,
  entries,
  partial,
}: {
  query: string
  onQueryChange: (next: string) => void
  entries: AlertHistoryEntry[]
  // Older pages exist, so search and export cover only what is loaded.
  partial: boolean
}) {
  const { t } = useTranslation('inbox')
  return (
    <>
      <Input
        type="search"
        className="w-56"
        aria-label={t('historyTools.search')}
        placeholder={t('historyTools.search')}
        value={query}
        onChange={(e) => {
          onQueryChange(e.target.value)
        }}
      />
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={entries.length === 0}
        onClick={() => {
          downloadCsv(
            'alert-history.csv',
            alertHistoryRows(
              COLUMNS.map((c) => t(`historyTools.columns.${c}`)),
              entries,
            ),
          )
        }}
      >
        <DownloadGlassIcon size="1.4em" aria-hidden="true" />
        {t('historyTools.export')}
      </Button>
      {partial && query.trim() !== '' ? (
        <p className="basis-full text-xs text-muted-foreground">
          {t('historyTools.partial')}
        </p>
      ) : null}
    </>
  )
}

// ref: a21511b5f04f
