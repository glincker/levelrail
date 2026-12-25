import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BellRingGlassIcon } from '@thesvg/ui-react'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { SkeletonTile } from '@/components/kit/Skeleton'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import {
  useAlertTuning,
  useApplyTuning,
  type TuningChange,
  type TuningResult,
  type TuningRow as Row,
} from '@/queries/alertTuning'
import { limitChange, useLimitText } from './limitText'
import { TuningRow } from './TuningRow'

// The rows are kept as they were shown, so a refresh behind the dialog cannot swap the plan.
interface Plan {
  rows: Row[]
  changes: TuningChange[]
}

interface Outcome {
  results: TuningResult[]
  undone: boolean
}

/** undoChanges swaps old and new for every limit that was really changed. */
function undoChanges(results: TuningResult[]): TuningChange[] {
  return results
    .filter((r) => r.status === 'applied' && r.action === 'set_limit')
    .map((r) => ({
      rule_id: r.rule_id,
      action: 'set_limit',
      old: r.new,
      new: r.old,
    }))
}

function Results({
  outcome: { results, undone },
  busy,
  onUndo,
}: {
  outcome: Outcome
  busy: boolean
  onUndo: () => void
}) {
  const { t } = useTranslation('alertTuning')
  const kept = results.filter((r) => r.status !== 'applied')
  return (
    <div
      role="status"
      className="space-y-2 rounded-lg border border-border p-3 text-sm"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="font-medium">
          {t(undone ? 'result.undone' : 'result.applied', {
            applied: results.length - kept.length,
            total: results.length,
          })}
        </p>
        {!undone && undoChanges(results).length > 0 ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={onUndo}
          >
            {t('result.undo')}
          </Button>
        ) : null}
      </div>
      {kept.length > 0 ? (
        <ul className="space-y-1 text-destructive">
          {kept.map((r) => (
            <li key={r.rule_id} className="break-words">
              {r.rule_name ?? r.rule_id}: {t(`status.${r.status}`)}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

function PlanDialog({
  plan,
  pending,
  error,
  onClose,
  onConfirm,
}: {
  plan: Plan
  pending: boolean
  error?: string
  onClose: () => void
  onConfirm: () => void
}) {
  const { t } = useTranslation('alertTuning')
  const limitText = useLimitText()
  const action = plan.changes[0]?.action ?? 'set_limit'
  const row = plan.rows[0]
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      title={t(`confirm.${action}.title`, { name: row?.rule_name ?? '' })}
      description={t(`confirm.${action}.body`)}
      consequences={
        action === 'end_mute' && row?.silence_broad
          ? [t('confirm.broad')]
          : undefined
      }
      confirmLabel={t(`confirm.${action}.button`)}
      tone={action === 'remove' ? 'destructive' : 'default'}
      requireTyped={action === 'remove' ? row?.rule_name : undefined}
      pending={pending}
      error={error}
      onConfirm={onConfirm}
    >
      {action === 'set_limit' ? (
        <ul className="space-y-2 text-sm">
          {plan.rows.map((r) => (
            <li key={r.rule_id} className="break-words">
              <span className="font-medium">{r.rule_name}</span>
              <span className="block text-muted-foreground">
                {t('confirm.oldNew', {
                  old: limitText(r, r.current),
                  new: limitText(r, r.suggestion),
                })}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
    </ConfirmDialog>
  )
}

export default function TuningPanel() {
  const { t } = useTranslation('alertTuning')
  const tuning = useAlertTuning()
  const apply = useApplyTuning()
  const [ticked, setTicked] = useState<string[]>([])
  const [plan, setPlan] = useState<Plan | null>(null)
  const [outcome, setOutcome] = useState<Outcome | null>(null)

  if (tuning.error && !tuning.data)
    return (
      <div className="space-y-2">
        <ApiErrorAlert error={tuning.error} />
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            void tuning.refetch()
          }}
        >
          {t('retry')}
        </Button>
      </div>
    )
  if (!tuning.data)
    return (
      <div role="status" aria-busy="true" aria-label={t('loading')}>
        <SkeletonTile className="h-32" />
      </div>
    )

  const { days, checked, rows } = tuning.data
  const chosen = rows.filter(
    (r) => ticked.includes(r.rule_id) && limitChange(r) !== null,
  )

  function review(planRows: Row[], changes: TuningChange[]) {
    apply.reset()
    setPlan({ rows: planRows, changes })
  }

  function run(changes: TuningChange[], undone: boolean) {
    apply.mutate(changes, {
      onSuccess: (res) => {
        setOutcome({ results: res.results, undone })
        setTicked([])
        setPlan(null)
      },
    })
  }

  return (
    <section className="space-y-3" aria-label={t('tab')}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">
          {t('intro', { days, checked })}
        </p>
        {chosen.length > 0 ? (
          <Button
            type="button"
            size="sm"
            disabled={apply.isPending}
            onClick={() => {
              review(
                chosen,
                chosen.flatMap((r) => limitChange(r) ?? []),
              )
            }}
          >
            {t('applySelected', { total: chosen.length })}
          </Button>
        ) : null}
      </div>
      {outcome ? (
        <Results
          outcome={outcome}
          busy={apply.isPending}
          onUndo={() => {
            run(undoChanges(outcome.results), true)
          }}
        />
      ) : null}
      {apply.error && !plan ? (
        <p role="alert" className="text-sm text-destructive">
          {apply.error.message}
        </p>
      ) : null}
      {rows.length === 0 ? (
        <EmptyState
          icon={<BellRingGlassIcon className="size-6" />}
          title={t('empty.title')}
          description={t('empty.body')}
        />
      ) : (
        <ul className="space-y-3">
          {rows.map((row) => (
            <TuningRow
              key={row.rule_id}
              row={row}
              days={days}
              checked={ticked.includes(row.rule_id)}
              busy={apply.isPending}
              onCheck={(on) => {
                setTicked((cur) =>
                  on
                    ? [...cur, row.rule_id]
                    : cur.filter((id) => id !== row.rule_id),
                )
              }}
              onChange={(change) => {
                review([row], [change])
              }}
            />
          ))}
        </ul>
      )}
      {plan ? (
        <PlanDialog
          plan={plan}
          pending={apply.isPending}
          error={apply.error?.message}
          onClose={() => {
            setPlan(null)
          }}
          onConfirm={() => {
            run(plan.changes, false)
          }}
        />
      ) : null}
    </section>
  )
}

// ref: e8e45e17c188
