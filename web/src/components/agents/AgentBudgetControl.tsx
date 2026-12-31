import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'
import { formatDateTime } from '@/lib/formatDate'
import {
  AGENT_ON_EXCEED,
  agentBudgetQueryOptions,
  isAgentOnExceed,
  type AgentOnExceed,
  useSetAgentBudget,
  type AgentBudget,
} from '../../queries/agentBudget'

function BudgetForm({
  agentId,
  budget,
}: Readonly<{ agentId: string; budget: AgentBudget }>) {
  const { t } = useTranslation('agentIdentities')
  const tf = useActionFeedbackT()
  const save = useSetAgentBudget(agentId)
  const [deploys, setDeploys] = useState(String(budget.max_deploys_per_day))
  const [deletes, setDeletes] = useState(String(budget.max_deletes_per_day))
  const [onExceed, setOnExceed] = useState<AgentOnExceed>(budget.on_exceed)
  const cap = (n: number) => (n === 0 ? t('budget.noCap') : String(n))
  return (
    <form
      className="flex flex-wrap items-end gap-2 text-xs"
      onSubmit={(e) => {
        e.preventDefault()
        void save
          .mutateAsync({
            max_deploys_per_day: Math.max(0, Number.parseInt(deploys, 10) || 0),
            max_deletes_per_day: Math.max(0, Number.parseInt(deletes, 10) || 0),
            on_exceed: onExceed,
          })
          .then(
            () => toast.add({ title: tf('agentBudgetSaved'), type: 'success' }),
            () => {},
          )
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
      <label className="flex flex-col gap-1">
        {t('budget.onExceed')}
        <NativeSelect
          className="h-8"
          value={onExceed}
          aria-describedby={`budget-hint-${agentId}`}
          onChange={(e) => {
            if (isAgentOnExceed(e.target.value)) setOnExceed(e.target.value)
          }}
        >
          {AGENT_ON_EXCEED.map((o) => (
            <option key={o} value={o}>
              {t(`budget.onExceedOption.${o}`)}
            </option>
          ))}
        </NativeSelect>
      </label>
      <Button
        type="submit"
        size="sm"
        variant="outline"
        disabled={save.isPending}
      >
        {t('budget.save')}
      </Button>
      <p id={`budget-hint-${agentId}`} className="w-full text-muted-foreground">
        {t(`budget.onExceedHint.${onExceed}`)}{' '}
        {t('budget.resets', {
          time: formatDateTime(new Date(budget.resets_at)),
        })}
      </p>
      {save.isError ? (
        <span className="text-destructive">{save.error.message}</span>
      ) : null}
    </form>
  )
}

export function AgentBudgetControl({ agentId }: Readonly<{ agentId: string }>) {
  const query = useQuery(agentBudgetQueryOptions(agentId))
  const { data } = query
  if (query.isError && !data) {
    return (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  }
  if (!data) return null
  return (
    <BudgetForm
      key={`${data.max_deploys_per_day}:${data.max_deletes_per_day}:${data.on_exceed}`}
      agentId={agentId}
      budget={data}
    />
  )
}

// ref: adf8b85ff4ba
