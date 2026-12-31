import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArchiveGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { engineHasBackups } from '@/lib/databaseCatalog'
import { backupHistoryKeys, triggerBackup } from '../../queries/backupHistory'
import type { DatabaseListEntry } from '../../types/databaseDetail'

type Outcome = 'started' | 'failed' | 'noTarget' | 'unsupported'

interface Line {
  name: string
  outcome: Outcome
  error?: string
}

function skipReason(db: DatabaseListEntry): Outcome | undefined {
  if (db.external || db.provision_state || !engineHasBackups(db.engine)) {
    return 'unsupported'
  }
  return db.backup_target_id ? undefined : 'noTarget'
}

/** BackUpAllDatabases sends one backup request per database and reports each. */
export function BackUpAllDatabases({
  databases,
}: Readonly<{ databases: readonly DatabaseListEntry[] }>) {
  const { t } = useTranslation('databases')
  const queryClient = useQueryClient()
  const [lines, setLines] = useState<Line[]>([])
  const [busy, setBusy] = useState(false)

  async function run() {
    setBusy(true)
    setLines([])
    for (const db of databases) {
      let line: Line
      const skip = skipReason(db)
      if (skip) {
        line = { name: db.name, outcome: skip }
      } else {
        try {
          await triggerBackup(db.name, {
            target_id: db.backup_target_id ?? '',
          })
          line = { name: db.name, outcome: 'started' }
          void queryClient.invalidateQueries({
            queryKey: backupHistoryKeys.all(db.name),
          })
        } catch (err) {
          const error = err instanceof Error ? err.message : String(err)
          line = { name: db.name, outcome: 'failed', error }
        }
      }
      setLines((cur) => [...cur, line])
    }
    setBusy(false)
  }

  if (databases.length < 2) return null
  return (
    <div className="space-y-1 border-b border-border p-(--card-spacing) text-sm">
      <Button
        variant="outline"
        size="sm"
        writeAction
        disabled={busy}
        onClick={() => void run()}
      >
        <ArchiveGlassIcon size="1.4em" aria-hidden="true" />
        {t('backUpAll.button')}
      </Button>
      <ul aria-live="polite" className="break-all text-muted-foreground">
        {lines.map((l) => (
          <li
            key={l.name}
            className={l.outcome === 'failed' ? 'text-destructive' : undefined}
          >
            {t(`backUpAll.${l.outcome}`, { name: l.name, error: l.error })}
          </li>
        ))}
      </ul>
    </div>
  )
}
