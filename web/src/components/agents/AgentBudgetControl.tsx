import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  agentBudgetQueryOptions,
  useSetAgentBudget,
  type AgentBudget,
} from '../../queries/agentBudget'

function BudgetForm({
  agentId,
  budget,
}: Readonly<{ agentId: string; budget: AgentBudget }>) {
  const { t } = useTranslation('agentIdentities')
  const save = useSetAgentBudget(agentId)
  const [deploys, setDeploys] = useState(String(budget.max_deploys_per_day))
  const [deletes, setDeletes] = useState(String(budget.max_deletes_per_day))
  const cap = (n: number) => (n === 0 ? t('budget.noCap') : String(n))
  return (
    <form
      className="flex flex-wrap items-end gap-2 text-xs"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate({
          max_deploys_per_day: Math.max(0, Number.parseInt(deploys, 10) || 0),
          max_deletes_per_day: Math.max(0, Number.parseInt(deletes, 10) || 0),
        })
      }}
    >
      <label className="flex flex-col gap-1">
        {t('budget.deploys', {
          used: budget.used_deploys,
          cap: cap(budget.max_deploys_per_day),
        })}
        <Input
          type="number"
          min={0}
          className="h-8 w-24"
          value={deploys}
          onChange={(e) => setDeploys(e.target.value)}
        />
      </label>
      <label className="flex flex-col gap-1">
        {t('budget.deletes', {
          used: budget.used_deletes,
          cap: cap(budget.max_deletes_per_day),
        })}
        <Input
          type="number"
          min={0}
          className="h-8 w-24"
          value={deletes}
          onChange={(e) => setDeletes(e.target.value)}
        />
      </label>
      <Button
        type="submit"
        size="sm"
        variant="outline"
        disabled={save.isPending}
      >
        {t('budget.save')}
      </Button>
      {save.isError ? (
        <span className="text-destructive">{save.error.message}</span>
      ) : null}
    </form>
  )
}

export function AgentBudgetControl({ agentId }: Readonly<{ agentId: string }>) {
  const { data } = useQuery(agentBudgetQueryOptions(agentId))
  if (!data) return null
  return (
    <BudgetForm
      key={`${data.max_deploys_per_day}:${data.max_deletes_per_day}`}
      agentId={agentId}
      budget={data}
    />
  )
}

// ref: adf8b85ff4ba
