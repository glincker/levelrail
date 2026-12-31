import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmAction } from '@/components/ui/confirm-action'
import {
  previewEnvironmentKeys,
  teardownPreviewEnvironment,
} from '../queries/previewEnvironments'
import type { PreviewEnvironment } from '../types/previewEnvironment'

interface Line {
  number: number
  outcome: 'removed' | 'partial' | 'failed'
  error?: string
}

/** PreviewBulkClose tears down the ticked previews one by one. */
export function PreviewBulkClose({
  appName,
  previews,
}: Readonly<{ appName: string; previews: PreviewEnvironment[] }>) {
  const { t } = useTranslation('previews')
  const queryClient = useQueryClient()
  const [excluded, setExcluded] = useState<ReadonlySet<number>>(new Set())
  const [lines, setLines] = useState<Line[]>([])
  const [busy, setBusy] = useState(false)
  const open = previews.filter((p) => p.state !== 'removal_failed')
  const chosen = open.filter((p) => !excluded.has(p.pr_number))
  const numbers = chosen.map((p) => `#${p.pr_number}`).join(', ')
  const databases = chosen.flatMap((p) =>
    (p.ephemeral_databases ?? []).map((d) => d.database_name),
  )

  async function run() {
    setBusy(true)
    setLines([])
    for (const { pr_number: number } of chosen) {
      let line: Line
      try {
        const outcome = await teardownPreviewEnvironment(appName, number)
        line = { number, outcome }
      } catch (err) {
        const error = err instanceof Error ? err.message : String(err)
        line = { number, outcome: 'failed', error }
      }
      setLines((cur) => [...cur, line])
    }
    setBusy(false)
    void queryClient.invalidateQueries({ queryKey: previewEnvironmentKeys.all })
  }

  if (open.length < 2 && lines.length === 0) return null
  return (
    <div className="space-y-1 text-sm">
      {open.length > 1 ? (
        <ConfirmAction
          trigger={(show) => (
            <Button
              type="button"
              size="sm"
              variant="outline"
              writeAction
              disabled={busy}
              onClick={() => {
                setExcluded(new Set())
                show()
              }}
            >
              <TrashGlassIcon size="1.4em" aria-hidden="true" />
              {t('bulkClose.button')}
            </Button>
          )}
          title={t('bulkClose.title')}
          consequences={[
            t('bulkClose.removes', { numbers }),
            databases.length > 0
              ? t('teardown.databases', { names: databases.join(', ') })
              : chosen.some((p) => p.databases_unknown)
                ? t('overview.bulk.databasesUnknown')
                : t('teardown.noDatabases'),
          ]}
          confirmLabel={t('bulkClose.confirm', { count: chosen.length })}
          confirmDisabled={chosen.length === 0}
          pending={busy}
          onConfirm={(close) => {
            void run()
            close()
          }}
        >
          <ul className="max-h-48 space-y-1 overflow-auto">
            {open.map((p) => (
              <li key={p.pr_number}>
                <label className="flex items-center gap-2">
                  <Checkbox
                    checked={!excluded.has(p.pr_number)}
                    onCheckedChange={(on) => {
                      setExcluded((cur) => {
                        const next = new Set(cur)
                        if (on) next.delete(p.pr_number)
                        else next.add(p.pr_number)
                        return next
                      })
                    }}
                  />
                  <span className="break-all font-mono">
                    #{p.pr_number} {p.branch}
                  </span>
                </label>
              </li>
            ))}
          </ul>
        </ConfirmAction>
      ) : null}
      <ul aria-live="polite" className="break-all text-muted-foreground">
        {lines.map((l) => (
          <li
            key={l.number}
            className={l.outcome === 'removed' ? undefined : 'text-destructive'}
          >
            {l.outcome === 'failed'
              ? `#${l.number}: ${l.error ?? ''}`
              : l.outcome === 'partial'
                ? t('teardown.partial', { number: l.number })
                : t('teardown.success', { number: l.number })}
          </li>
        ))}
      </ul>
    </div>
  )
}
