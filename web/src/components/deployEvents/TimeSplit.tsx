import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { barWidthClass, formatMs } from '../../lib/deployEvents'
import { useDeployBudget, useSetDeployBudget } from '../../queries/deployBudget'
import { useDeployTimeSplit } from '../../queries/deployTimeline'

function BudgetForm({ app, totalMs }: { app: string; totalMs: number }) {
  const { t } = useTranslation('deployEvents')
  const budget = useDeployBudget(app)
  const save = useSetDeployBudget(app)
  const [draft, setDraft] = useState<string | null>(null)
  const current = budget.data?.budget_seconds
  if (typeof current !== 'number') return null
  const value = draft ?? String(current)
  const seconds = Number(value)
  const valid = value !== '' && Number.isInteger(seconds) && seconds >= 0
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (valid) save.mutate(seconds, { onSuccess: () => setDraft(null) })
  }
  return (
    <form onSubmit={submit} className="mt-4 flex flex-col gap-2 border-t pt-3">
      <label htmlFor="deploy-budget" className="text-sm font-medium">
        {t('timeSplit.budgetLabel')}
      </label>
      <div className="flex gap-2">
        <Input
          id="deploy-budget"
          type="number"
          min="0"
          step="1"
          value={value}
          aria-describedby="deploy-budget-hint"
          onChange={(e) => {
            setDraft(e.target.value)
          }}
        />
        <Button
          type="submit"
          size="sm"
          variant="outline"
          disabled={!valid || draft === null || save.isPending}
        >
          {t('timeSplit.budgetSave')}
        </Button>
      </div>
      <p id="deploy-budget-hint" className="text-xs text-muted-foreground">
        {t('timeSplit.budgetHint')}
      </p>
      {save.isError && (
        <p role="alert" className="text-xs text-tone-danger">
          {t('timeSplit.saveError')}
        </p>
      )}
      {current > 0 &&
        (totalMs > current * 1000 ? (
          <p className="text-sm text-tone-warning">
            {t('timeSplit.over', { over: formatMs(totalMs - current * 1000) })}
          </p>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('timeSplit.within')}
          </p>
        ))}
    </form>
  )
}

export function TimeSplit({
  id,
  app,
  revision,
}: {
  id: string
  app: string
  revision: string
}) {
  const { t } = useTranslation('deployEvents')
  const split = useDeployTimeSplit(id, revision).data
  if (!split) return null
  const rows = [
    { key: 'work', ms: split.work_ms, color: 'bg-tone-info-solid' },
    { key: 'wait', ms: split.wait_ms, color: 'bg-tone-warning-solid' },
    { key: 'other', ms: split.other_ms, color: 'bg-muted-foreground' },
  ] as const
  const largest = split.largest_wait
  return (
    <section
      aria-label={t('timeSplit.title')}
      className="rounded-xl border p-4"
    >
      <h2 className="text-sm font-medium">{t('timeSplit.title')}</h2>
      <ul className="mt-3 flex flex-col gap-2">
        {rows.map((r) => (
          <li
            key={r.key}
            className="grid grid-cols-[6rem_1fr_4.5rem] items-center gap-3 text-sm"
          >
            <span className="text-muted-foreground">
              {t(`timeSplit.${r.key}`)}
            </span>
            <span aria-hidden="true" className="h-2 rounded-full bg-muted">
              <span
                className={`block h-2 rounded-full ${r.color} ${barWidthClass(r.ms, split.total_ms)}`}
              />
            </span>
            <span className="text-right tabular-nums">{formatMs(r.ms)}</span>
          </li>
        ))}
      </ul>
      <p className="mt-3 text-sm font-medium">
        {largest
          ? t('timeSplit.largest', {
              kind: t(`timeSplit.kinds.${largest.kind}` as 'timeSplit.work', {
                defaultValue: largest.kind,
              }),
              time: formatMs(largest.ms),
            })
          : t('timeSplit.noWait')}
      </p>
      {app !== '' && <BudgetForm app={app} totalMs={split.total_ms} />}
    </section>
  )
}

// ref: 57f858d2d733
