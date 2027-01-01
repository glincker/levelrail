import '@/styles/material.css'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import {
  ArchiveGlassIcon,
  PauseGlassIcon,
  PlayGlassIcon,
  TagGlassIcon,
  TriangleAlertGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { SleepBulkActions } from './sleep/SleepBulkActions'
import {
  planBulk,
  type BulkItemResult as ItemResult,
  type DbBulkAction,
} from '../lib/databasesFilter'
import { BulkTagDialog } from './resources/BulkTagDialog'
import type { BulkTagAction } from '../queries/resources'
import { BulkResultList } from './databases/BulkResultList'
import { DatabaseFanoutActions } from './databases/DatabaseFanoutActions'
import { databaseKeys } from '../queries/databases'
import { backupHistoryKeys } from '../queries/backupHistory'
import { postDatabasesBulk } from '../queries/databasesBulk'
import type { DatabaseListEntry } from '../types/databaseDetail'

function BulkDialog({
  action,
  databases,
  onClose,
}: {
  action: DbBulkAction
  databases: readonly DatabaseListEntry[]
  onClose: (applied: boolean) => void
}) {
  const { t } = useTranslation('databases')
  const queryClient = useQueryClient()
  const [plan] = useState(() => planBulk(action, databases))
  const [results, setResults] = useState<ItemResult[] | null>(null)
  const [running, setRunning] = useState(false)
  const targets = databases.filter((db) =>
    plan.some((p) => p.name === db.name && p.status === 'planned'),
  )
  const label = t(`bulk.action.${action}`)

  const apply = async () => {
    setRunning(true)
    const names = targets.map((db) => db.name)
    let done: ItemResult[]
    try {
      done = await postDatabasesBulk({
        action,
        names,
        confirm_count: action === 'stop' ? names.length : undefined,
      })
    } catch (err) {
      const reason = err instanceof Error ? err.message : undefined
      done = names.map((name) => ({ name, status: 'error', reason }))
    }
    const byName = new Map(done.map((r) => [r.name, r]))
    setResults(plan.map((p) => byName.get(p.name) ?? p))
    setRunning(false)
    void queryClient.invalidateQueries({ queryKey: databaseKeys.all })
    if (action === 'backup') {
      for (const name of names) {
        void queryClient.invalidateQueries({
          queryKey: backupHistoryKeys.list(name),
        })
      }
    }
  }

  const summary = results
    ? {
        ok: results.filter((r) => r.status === 'ok').length,
        skipped: results.filter((r) => r.status === 'skipped').length,
        failed: results.filter(
          (r) => r.status !== 'ok' && r.status !== 'skipped',
        ).length,
      }
    : null

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !running) onClose(results !== null)
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {results
              ? t('bulk.resultsTitle', { action: label })
              : t('bulk.reviewTitle', {
                  action: label,
                  count: databases.length,
                })}
          </DialogTitle>
          <DialogDescription>
            {summary ? t('bulk.summary', summary) : t('bulk.reviewDescription')}
          </DialogDescription>
        </ModalHeader>
        <BulkResultList results={results ?? plan} />
        {action === 'stop' && !results && targets.length > 0 ? (
          <p className="flex items-start gap-1.5 text-sm text-foreground">
            <TriangleAlertGlassIcon
              className="mt-0.5 size-5 shrink-0 text-tone-warning"
              aria-hidden="true"
            />
            {t('bulk.stopWarning', { count: targets.length })}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={running}
            onClick={() => {
              onClose(results !== null)
            }}
          >
            {results ? t('bulk.close') : t('bulk.cancel')}
          </Button>
          {results ? null : (
            <Button
              type="button"
              variant={action === 'stop' ? 'destructive' : 'default'}
              disabled={targets.length === 0 || running}
              onClick={() => {
                void apply()
              }}
            >
              {running
                ? t('bulk.working')
                : t('bulk.confirm', { action: label, count: targets.length })}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

const ACTIONS: { value: DbBulkAction; icon: typeof PlayGlassIcon }[] = [
  { value: 'start', icon: PlayGlassIcon },
  { value: 'stop', icon: PauseGlassIcon },
  { value: 'backup', icon: ArchiveGlassIcon },
]

/** DatabasesBulkBar runs start, stop, backup or tagging on the selected databases. */
export function DatabasesBulkBar({
  selected,
  onClear,
}: {
  selected: readonly DatabaseListEntry[]
  onClear: () => void
}) {
  const { t } = useTranslation('databases')
  const [action, setAction] = useState<DbBulkAction | null>(null)
  const count = selected.length
  const queryClient = useQueryClient()
  // A move or restart can drop rows from the filtered list; keep its dialog up.
  const [fanoutOpen, setFanoutOpen] = useState(false)
  // Names are snapshotted so the results stay right after the selection clears.
  const [tagging, setTagging] = useState<{
    action: BulkTagAction
    names: string[]
  } | null>(null)
  return (
    <>
      <p role="status" aria-live="polite" className="sr-only">
        {count > 0 ? t('bulk.selected', { count }) : ''}
      </p>
      {/* Extra scroll room so the fixed bar never covers the last row. */}
      {count > 0 ? <div aria-hidden="true" className="h-16" /> : null}
      {count > 0 || fanoutOpen ? (
        <div
          role="region"
          aria-label={t('bulk.region')}
          data-dock-avoid=""
          className="fixed bottom-[calc(4.5rem+env(safe-area-inset-bottom))] md:bottom-[max(1.5rem,env(safe-area-inset-bottom))] left-1/2 z-30 flex w-max max-w-[calc(100vw-1rem)] -translate-x-1/2 flex-wrap items-center justify-center gap-2 max-sm:w-[calc(100vw-1rem)] max-sm:flex-nowrap max-sm:justify-start max-sm:overflow-x-auto max-sm:[&>*]:shrink-0 glass glass-thick rounded-xl px-3 py-2"
        >
          <span className="text-sm font-medium" aria-hidden="true">
            {t('bulk.selected', { count })}
          </span>
          {ACTIONS.map(({ value, icon: Icon }) => (
            <Button
              key={value}
              type="button"
              size="sm"
              variant={value === 'stop' ? 'outline' : 'default'}
              onClick={() => {
                setAction(value)
              }}
            >
              <Icon size="1.4em" aria-hidden="true" />
              {t(`bulk.action.${value}`)}
            </Button>
          ))}
          {(['add', 'remove'] as const).map((value) => (
            <Button
              key={value}
              type="button"
              size="sm"
              variant="outline"
              onClick={() => {
                setTagging({
                  action: value,
                  names: selected.map((db) => db.name),
                })
              }}
            >
              <TagGlassIcon size="1.4em" aria-hidden="true" />
              {t(value === 'add' ? 'bulk.addTag' : 'bulk.removeTag')}
            </Button>
          ))}
          <DatabaseFanoutActions
            databases={selected}
            onApplied={onClear}
            onOpenChange={setFanoutOpen}
          />
          <SleepBulkActions
            databases={selected.map((db) => db.name)}
            onApplied={onClear}
          />
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t('bulk.clear')}
            onClick={onClear}
          >
            <XGlassIcon size="1.4em" />
          </Button>
        </div>
      ) : null}
      {tagging ? (
        <BulkTagDialog
          open
          onOpenChange={(open) => {
            if (!open) setTagging(null)
          }}
          action={tagging.action}
          selected={tagging.names.map((name) => ({ kind: 'database', name }))}
          onDone={() => {
            void queryClient.invalidateQueries({ queryKey: databaseKeys.all })
            onClear()
          }}
        />
      ) : null}
      {action ? (
        <BulkDialog
          action={action}
          databases={selected}
          onClose={(applied) => {
            setAction(null)
            if (applied) onClear()
          }}
        />
      ) : null}
    </>
  )
}
