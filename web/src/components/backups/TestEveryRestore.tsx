import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { backupProtectionKeys } from '../../queries/backupProtection'
import { runDrill } from '../../queries/restoreDrillBatch'
import type { ProofTile } from './proofTiles'

interface Line {
  key: string
  label: string
  outcome: 'testing' | 'passed' | 'failed'
  error?: string
}

/** TestEveryRestore drills each restorable resource in turn and reports it. */
export function TestEveryRestore({ tiles }: Readonly<{ tiles: ProofTile[] }>) {
  const { t } = useTranslation('backupOffServer')
  const { can } = useAbilities()
  const queryClient = useQueryClient()
  const [lines, setLines] = useState<Line[]>([])
  const [busy, setBusy] = useState(false)
  const testable = tiles.filter(
    (x) => x.backupId && x.state !== 'off_server' && x.state !== 'no_backup',
  )

  async function run() {
    setBusy(true)
    setLines([])
    for (const tile of testable) {
      const base = { key: tile.key, label: tile.label }
      setLines((cur) => [...cur, { ...base, outcome: 'testing' }])
      let line: Line
      try {
        const drill = await runDrill(tile.backupId ?? '')
        line = {
          ...base,
          outcome: drill.status === 'passed' ? 'passed' : 'failed',
          error: drill.error ?? drill.status,
        }
      } catch (err) {
        const error = err instanceof Error ? err.message : String(err)
        line = { ...base, outcome: 'failed', error }
      }
      setLines((cur) => cur.map((l) => (l.key === line.key ? line : l)))
      void queryClient.invalidateQueries({
        queryKey: backupProtectionKeys.all,
      })
    }
    setBusy(false)
  }

  if (testable.length < 2 || !can('write:sensitive')) return null
  const done = lines.filter((l) => l.outcome !== 'testing').length
  return (
    <div className="space-y-1 text-sm">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={busy}
        onClick={() => void run()}
      >
        <ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />
        {t('testAll.button')}
      </Button>
      {lines.length > 0 ? (
        <p role="status" className="text-muted-foreground">
          {t('testAll.progress', { done, total: testable.length })}
        </p>
      ) : null}
      <ul className="break-all text-muted-foreground">
        {lines.map((l) => (
          <li
            key={l.key}
            className={l.outcome === 'failed' ? 'text-destructive' : undefined}
          >
            {t(`testAll.${l.outcome}`, { name: l.label, error: l.error })}
          </li>
        ))}
      </ul>
    </div>
  )
}
