import { useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useAbilities } from '../../hooks/useAbilities'
import { previewsOverviewKey } from '../../queries/previewsOverview'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../queries/runtimeSettings'

const MEMORY_KEY = 'preview.budget_memory_mib'
const CPU_KEY = 'preview.budget_cpu_millis'
const FIELDS = [
  { key: MEMORY_KEY, label: 'memory', max: 4194304 },
  { key: CPU_KEY, label: 'cpu', max: 1024000 },
] as const

/** Edits the two preview budgets; renders nothing for callers who cannot save them. */
export function PreviewBudgetEditor() {
  const { can } = useAbilities()
  return can('root') ? <BudgetForm /> : null
}

function BudgetForm() {
  const { t } = useTranslation('previewBudget')
  const queryClient = useQueryClient()
  const { data } = useRuntimeSettings([MEMORY_KEY, CPU_KEY])
  const save = useSetRuntimeSetting()
  const [draft, setDraft] = useState<Record<string, string> | null>(null)
  const [error, setError] = useState('')
  const [closed, setClosed] = useState(false)
  const current: Record<string, string> = {}
  for (const s of data?.settings ?? []) current[s.key] = String(s.value)
  if (FIELDS.some((f) => current[f.key] === undefined)) return null

  if (!draft) {
    return (
      <Button
        type="button"
        size="sm"
        variant="outline"
        // Back from the form, so focus returns to where it was opened.
        autoFocus={closed}
        onClick={() => {
          setError('')
          setDraft(current)
        }}
      >
        {t('edit')}
      </Button>
    )
  }

  const fieldValid = (f: (typeof FIELDS)[number]) => {
    const n = Number(draft[f.key])
    return draft[f.key] !== '' && Number.isInteger(n) && n >= 0 && n <= f.max
  }
  const valid = FIELDS.every(fieldValid)

  function close() {
    setClosed(true)
    setDraft(null)
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!draft || !valid) return
    setError('')
    try {
      for (const f of FIELDS) {
        const value = String(Number(draft[f.key]))
        if (value !== current[f.key])
          await save.mutateAsync({ key: f.key, value })
      }
      close()
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      void queryClient.invalidateQueries({ queryKey: previewsOverviewKey })
    }
  }

  return (
    <form
      noValidate
      className="flex flex-wrap items-end gap-3 text-sm"
      onSubmit={(e) => void submit(e)}
    >
      {FIELDS.map((f, i) => (
        <label key={f.key} className="block">
          {t(f.label)}
          <Input
            className="mt-1 w-36"
            type="number"
            autoFocus={i === 0}
            aria-invalid={!fieldValid(f)}
            inputMode="numeric"
            min={0}
            max={f.max}
            value={draft[f.key] ?? ''}
            onChange={(e) => setDraft({ ...draft, [f.key]: e.target.value })}
          />
        </label>
      ))}
      <Button type="submit" size="sm" disabled={!valid || save.isPending}>
        {t('save')}
      </Button>
      <Button type="button" size="sm" variant="ghost" onClick={close}>
        {t('cancel')}
      </Button>
      <p className="basis-full text-xs text-muted-foreground">{t('note')}</p>
      {error ? (
        <p role="alert" className="basis-full text-destructive">
          {error}
        </p>
      ) : null}
    </form>
  )
}
