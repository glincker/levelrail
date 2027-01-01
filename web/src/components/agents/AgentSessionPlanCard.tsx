import { useTranslation } from 'react-i18next'
import { UndoGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { GlassTile } from '@/components/ui/glass-tile'
import { LoadError } from '@/components/LoadError'
import { formatDateTime } from '@/lib/formatDate'
import {
  useAgentSessionPlan,
  type AgentSessionStep,
  type AgentSitting,
} from '../../queries/agentSessionPlan'

const REVERSAL = {
  exact: { key: 'exact', variant: 'success' },
  'restore point': { key: 'restorePoint', variant: 'warning' },
  none: { key: 'none', variant: 'muted' },
} as const

function StepRow({
  step,
  outcome,
}: Readonly<{ step: AgentSessionStep; outcome?: string }>) {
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
      {step.note ? <p className="text-muted-foreground">{step.note}</p> : null}
      {outcome ? <p className="font-medium">{outcome}</p> : null}
    </li>
  )
}

function Sitting({
  sitting,
  cli,
}: Readonly<{ sitting: AgentSitting; cli: string }>) {
  const { t } = useTranslation('agentIdentities')
  const outcome = (i: number) => {
    const blocked = sitting.blocked.find((b) => b.step === i)
    if (blocked) return t(`sessionPlan.blocked.${blocked.code}`)
    const by = sitting.skipped.find((s) => s.step === i)?.by
    if (by === undefined) return undefined
    const position = sitting.order.findIndex((a) => a.step === by) + 1
    return t('sessionPlan.covered', { position })
  }
  return (
    <div className="border-t border-border pt-1">
      <p className="font-medium">
        {formatDateTime(new Date(sitting.started_at))} -{' '}
        {formatDateTime(new Date(sitting.ended_at))}
      </p>
      {sitting.order.length > 0 ? (
        <>
          <p className="text-muted-foreground">{t('sessionPlan.order')}</p>
          <ol className="list-decimal space-y-0.5 pl-5">
            {sitting.order.map((a) => (
              <li key={a.step}>
                <code className="break-all select-all">
                  {cli} {sitting.steps[a.step]?.command}
                </code>
              </li>
            ))}
          </ol>
        </>
      ) : null}
      <ul className="divide-y divide-border">
        {sitting.steps.map((step, i) => (
          <StepRow
            key={`${step.created_at}-${step.path}-${i}`}
            step={step}
            outcome={outcome(i)}
          />
        ))}
      </ul>
    </div>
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
      className="space-y-1.5 rounded-lg border border-border p-2 text-xs"
    >
      <h4 className="flex items-center gap-1.5 font-medium">
        <GlassTile size="sm" tone="muted">
          <UndoGlassIcon />
        </GlassTile>
        {t('sessionPlan.title')}
      </h4>
      {plan.isPending ? (
        <p className="text-muted-foreground">{t('sessionPlan.loading')}</p>
      ) : null}
      {plan.isSuccess && sittings.length === 0 ? (
        <p className="text-muted-foreground">{t('sessionPlan.empty')}</p>
      ) : null}
      {sittings.map((s) => (
        <Sitting key={s.started_at} sitting={s} cli={cli} />
      ))}
      {plan.data?.truncated ? (
        <p className="text-muted-foreground">{t('sessionPlan.truncated')}</p>
      ) : null}
      <p className="text-muted-foreground">{t('sessionPlan.hint')}</p>
    </section>
  )
}

// ref: 214e0f30a373
