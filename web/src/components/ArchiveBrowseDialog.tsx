import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { useArchiveRows } from '../queries/archives'
import type { ArchiveBundle } from '../queries/archives'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { LoadError } from './LoadError'

const PAGE = 25

function cell(v: unknown): string {
  if (v === null || v === undefined) return ''
  return typeof v === 'string' ? v : JSON.stringify(v)
}

export function ArchiveBrowseDialog({
  bundle,
  onClose,
}: {
  bundle: ArchiveBundle | null
  onClose: () => void
}) {
  const { t } = useTranslation('archives')
  const tables = bundle ? Object.keys(bundle.rows).sort() : []
  const [table, setTable] = useState('')
  const [offset, setOffset] = useState(0)
  const active =
    table !== '' && tables.includes(table) ? table : (tables[0] ?? '')
  const rows = useArchiveRows(bundle?.id ?? '', bundle ? active : '', offset)
  const total = rows.data?.total ?? 0
  const columns = rows.data?.rows[0] ? Object.keys(rows.data.rows[0]) : []

  return (
    <ModalShell
      open={bundle !== null}
      onOpenChange={(open) => {
        if (!open) {
          setTable('')
          setOffset(0)
          onClose()
        }
      }}
      size="xl"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="font-mono text-sm">
            {t('browseDialog.title', { id: bundle?.id ?? '' })}
          </DialogTitle>
        </ModalHeader>
        <div
          role="group"
          aria-label={t('browseDialog.table')}
          className="flex flex-wrap items-center gap-2"
        >
          <span className="text-xs text-muted-foreground">
            {t('browseDialog.table')}
          </span>
          {tables.map((name) => (
            <Button
              key={name}
              size="sm"
              aria-pressed={name === active}
              variant={name === active ? 'default' : 'outline'}
              onClick={() => {
                setTable(name)
                setOffset(0)
              }}
            >
              {name}
            </Button>
          ))}
        </div>
        {rows.isError ? (
          <LoadError error={rows.error} onRetry={() => void rows.refetch()} />
        ) : null}
        <div className="max-h-[50vh] overflow-auto rounded-lg border border-border">
          <table
            aria-label={t('a11y.tables.archiveFiles', { ns: 'common' })}
            className="w-full text-left text-xs"
          >
            <thead className="sticky top-0 bg-card text-muted-foreground">
              <tr>
                {columns.map((c) => (
                  <th key={c} className="px-2 py-1.5 font-medium">
                    {c}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {(rows.data?.rows ?? []).map((r, i) => (
                <tr key={`${offset}-${i}`}>
                  {columns.map((c) => (
                    <td
                      key={c}
                      className="max-w-64 truncate px-2 py-1.5 font-mono"
                    >
                      <ClipReveal text={cell(r[c])} />
                      {cell(r[c])}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <ModalFooter>
          <span className="text-xs text-muted-foreground">
            {rows.data
              ? t('browseDialog.page', {
                  from: total === 0 ? 0 : offset + 1,
                  to: Math.min(offset + PAGE, total),
                  total,
                })
              : null}
          </span>
          <div className="flex gap-2">
            <Button
              variant="outline"
              size="sm"
              disabled={offset === 0}
              onClick={() => {
                setOffset(Math.max(0, offset - PAGE))
              }}
            >
              {t('browseDialog.prev')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={offset + PAGE >= total}
              onClick={() => {
                setOffset(offset + PAGE)
              }}
            >
              {t('browseDialog.next')}
            </Button>
            <Button variant="outline" size="sm" onClick={onClose}>
              {t('browseDialog.close')}
            </Button>
          </div>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
