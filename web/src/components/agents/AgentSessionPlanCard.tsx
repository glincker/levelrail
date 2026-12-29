import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { LoadError } from '@/components/LoadError'
import { formatDateTime } from '@/lib/formatDate'
import {
  useAgentSessionPlan,
  type AgentSessionStep,
} from '../../queries/agentSessionPlan'

const REVERSAL = {
  exact: { key: 'exact', variant: 'success' },
  'restore point': { key: 'restorePoint', variant: 'warning' },
  none: { key: 'none', variant: 'muted' },
} as const

function StepRow({
  step,
  cli,
}: Readonly<{ step: AgentSessionStep; cli: string }>) {
  const { t } = useTranslation('agentIdentities')
  const reversal = REVERSAL[step.reversal] ?? REVERSAL.none
  return (
    <li className="space-y-0.5 py-1">
      <div className="flex flex-wrap items-center gap-1.5">
        <code className="min-w-0 flex-1 break-all">
          {step.method} {step.path}
        </code>
        <Badge variant={reversal.variant}>
          {t(`sessionPlan.reversal.${reversal.key}`)}
        </Badge>
      </div>
      {step.command ? (
        <code className="block break-all select-all">
          {cli} {step.command}
        </code>
      ) : null}
      {step.note ? <p className="text-muted-foreground">{step.note}</p> : null}
    </li>
  )
}

/** Read only: lists how each sitting could be reversed and runs nothing. */
export function AgentSessionPlanCard({
  agentId,
  cli,
}: Readonly<{ agentId: string; cli: string }>) {
  const { t } = useTranslation('agentIdentities')
  const plan = useAgentSessionPlan(agentId)
  const sittings = plan.data?.sessions ?? []

  if (plan.isError) {
    return (
      <LoadError
        title={t('sessionPlan.title')}
        error={plan.error}
        onRetry={() => void plan.refetch()}
      />
    )
  }
  return (
    <section
      aria-label={t('sessionPlan.title')}
      className="space-y-1.5 rounded-md border border-border p-2 text-xs"
    >
      <h4 className="font-medium">{t('sessionPlan.title')}</h4>
      <p className="text-muted-foreground">{t('sessionPlan.hint')}</p>
      {plan.isPending ? (
        <p className="text-muted-foreground">{t('sessionPlan.loading')}</p>
      ) : null}
      {plan.isSuccess && sittings.length === 0 ? (
        <p className="text-muted-foreground">{t('sessionPlan.empty')}</p>
      ) : null}
      {sittings.map((s) => (
        <div key={s.started_at} className="border-t border-border pt-1">
          <p className="font-medium">
            {formatDateTime(new Date(s.started_at))} -{' '}
            {formatDateTime(new Date(s.ended_at))}
          </p>
          <ul className="divide-y divide-border">
            {s.steps.map((step, i) => (
              <StepRow
                key={`${step.created_at}-${step.path}-${i}`}
                step={step}
                cli={cli}
              />
            ))}
          </ul>
        </div>
      ))}
      {plan.data?.truncated ? (
        <p className="text-muted-foreground">{t('sessionPlan.truncated')}</p>
      ) : null}
    </section>
  )
}

// ref: 214e0f30a373
