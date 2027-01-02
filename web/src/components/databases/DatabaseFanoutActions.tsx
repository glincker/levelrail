import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { FolderGlassIcon, RotateCwGlassIcon } from '@thesvg/ui-react'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { useAbilities } from '../../hooks/useAbilities'
import type { BulkItemResult } from '../../lib/databasesFilter'
import {
  databaseKeys,
  restartDatabase,
  setDatabaseProject,
} from '../../queries/databases'
import { useProjectListOptional } from '../../queries/projects'
import type { DatabaseListEntry } from '../../types/databaseDetail'
import { BulkResultList } from './BulkResultList'

type FanoutAction = 'restart' | 'move'

function planFanout(
  action: FanoutAction,
  databases: readonly DatabaseListEntry[],
): BulkItemResult[] {
  return databases.map((db): BulkItemResult => {
    const skip = (reason: string): BulkItemResult => ({
      name: db.name,
      status: 'skipped',
      reason,
    })
    if (action === 'restart') {
      if (db.external) return skip('external')
      if (db.provision_state) return skip('notCreated')
      if (db.suspended) return skip('stopped')
    }
    return { name: db.name, status: 'planned' }
  })
}

function FanoutDialog({
  action,
  databases,
  onClose,
}: {
  action: FanoutAction
  databases: readonly DatabaseListEntry[]
  onClose: (applied: boolean) => void
}) {
  const { t } = useTranslation('databases')
  const { t: tf } = useTranslation('databasesFanout')
  const queryClient = useQueryClient()
  const projects = useProjectListOptional()
  const [plan] = useState(() => planFanout(action, databases))
  const [projectId, setProjectId] = useState<string | null>(null)
  const [results, setResults] = useState<BulkItemResult[] | null>(null)
  const [running, setRunning] = useState(false)
  const targets = plan.filter((p) => p.status === 'planned')
  const label = tf(`action.${action}`)

  const runOne = async (name: string): Promise<BulkItemResult> => {
    try {
      if (action === 'restart') await restartDatabase(name)
      else await setDatabaseProject(name, projectId ?? '')
      return { name, status: 'ok' }
    } catch (err) {
      const reason = err instanceof Error ? err.message : undefined
      return { name, status: 'error', reason }
    }
  }

  const apply = async () => {
    setRunning(true)
    const done = new Map<string, BulkItemResult>()
    // One at a time so a fleet of restarts does not hit the host at once.
    for (const { name } of targets) done.set(name, await runOne(name))
    setResults(plan.map((p) => done.get(p.name) ?? p))
    setRunning(false)
    void queryClient.invalidateQueries({ queryKey: databaseKeys.all })
  }

  const summary = results
    ? {
        ok: results.filter((r) => r.status === 'ok').length,
        skipped: results.filter((r) => r.status === 'skipped').length,
        failed: results.filter((r) => r.status === 'error').length,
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
            {summary ? t('bulk.summary', summary) : tf('description')}
          </DialogDescription>
        </ModalHeader>
        {action === 'move' && !results ? (
          <label className="grid gap-1.5 text-sm font-medium">
            {tf('projectLabel')}
            <select
              className="h-9 rounded-md border border-border bg-background px-2 text-sm"
              value={projectId ?? '__unset'}
              disabled={running}
              onChange={(e) => {
                setProjectId(e.target.value)
              }}
            >
              <option value="__unset" disabled>
                {tf('projectChoose')}
              </option>
              <option value="">{tf('projectNone')}</option>
              {(projects.data ?? []).map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        <BulkResultList results={results ?? plan} />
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
              disabled={
                running ||
                targets.length === 0 ||
                (action === 'move' && projectId === null)
              }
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

/** DatabaseFanoutActions restarts or moves the selection, one request each. */
export function DatabaseFanoutActions({
  databases,
  onApplied,
  onOpenChange,
}: {
  databases: readonly DatabaseListEntry[]
  onApplied: () => void
  onOpenChange?: (open: boolean) => void
}) {
  const { t } = useTranslation('databasesFanout')
  const { can } = useAbilities()
  const [action, setAction] = useState<FanoutAction | null>(null)
  const show = (next: FanoutAction | null) => {
    setAction(next)
    onOpenChange?.(next !== null)
  }
  return (
    <>
      {can('write:sensitive') ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            show('restart')
          }}
        >
          <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
          {t('action.restart')}
        </Button>
      ) : null}
      {can('write') ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            show('move')
          }}
        >
          <FolderGlassIcon size="1.4em" aria-hidden="true" />
          {t('action.move')}
        </Button>
      ) : null}
      {action ? (
        <FanoutDialog
          action={action}
          databases={databases}
          onClose={(applied) => {
            show(null)
            if (applied) onApplied()
          }}
        />
      ) : null}
    </>
  )
}

// ref: 679c98a8caf2
