import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useRecordInPlace } from '../../queries/adoptDiscovery'
import { choiceFor, type BringGroup } from './bringModel'
import type { AdoptChoice } from '../../queries/adoptDiscovery'

interface Result {
  name: string
  error: string | null
}

/** BringRunApply records the watched groups one by one and reports each; managed ones go to migration. */
export function BringRunApply({
  groups,
  picks,
}: {
  groups: BringGroup[]
  picks: Partial<Record<string, AdoptChoice>>
}) {
  const { t } = useTranslation('liftBring')
  const record = useRecordInPlace()
  const [results, setResults] = useState<Partial<Record<string, Result>>>({})
  const [busy, setBusy] = useState(false)
  const open = groups.filter((g) => !g.adopted)
  const watched = open.filter((g) => choiceFor(g, picks) === 'watch')
  const managed = open.filter((g) => choiceFor(g, picks) === 'manage')

  async function apply() {
    setBusy(true)
    for (const g of watched) {
      let error: string | null = null
      try {
        await record.mutateAsync(g.id)
      } catch (e) {
        error = e instanceof Error ? e.message : String(e)
      }
      setResults((r) => ({ ...r, [g.id]: { name: g.name, error } }))
    }
    setBusy(false)
  }

  const lines = Object.entries(results)
  return (
    <div className="space-y-3 border-t pt-3 text-sm">
      <Button
        disabled={busy || watched.length === 0}
        onClick={() => void apply()}
      >
        {busy ? t('recording') : t('record', { count: watched.length })}
      </Button>
      <ul aria-live="polite" className="space-y-1">
        {lines.map(([id, r]) =>
          r ? (
            <li
              key={id}
              className={r.error ? 'text-destructive' : 'text-muted-foreground'}
            >
              {r.error
                ? t('failed', { name: r.name, error: r.error })
                : t('recorded', { name: r.name })}
            </li>
          ) : null,
        )}
      </ul>
      {managed.length > 0 ? (
        <p>
          {t('manageNext', { names: managed.map((g) => g.name).join(', ') })}{' '}
          <Link to="/migrate" className="font-medium text-brand underline">
            {t('openMigrate')}
          </Link>
        </p>
      ) : null}
    </div>
  )
}

// ref: 3dfe401cf507
