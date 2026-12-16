import { useEffect, useRef } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { toast } from '@/components/ui/toast'
import { StepUpDialog } from '../env/StepUpDialog'
import { useCanvasReview } from '../../hooks/useCanvasReview'
import { hasPlanOps, type DraftOp } from '../../lib/canvasDraft'
import { useDiscardCanvasDraft } from '../../queries/canvasDraft'
import { CanvasReviewDialog } from './CanvasReviewDialog'

// Mounted only after Apply is pressed, so the review code loads on demand.
export default function PendingDraftApply({
  projectId,
  projectName,
  ops,
  onDone,
}: {
  projectId: string
  projectName: string
  ops: readonly DraftOp[]
  onDone: () => void
}) {
  const t = useUntypedNamespaceT('canvas')
  const review = useCanvasReview(projectId, projectName, ops)
  const discard = useDiscardCanvasDraft()
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return
    started.current = true
    review.review()
  }, [review])

  async function onApply() {
    const result = await review.apply().catch(() => null)
    if (!result) return
    toast.add(
      result.ok
        ? { title: t('toast.applied'), type: 'success' }
        : { title: t('toast.failed'), type: 'error' },
    )
    if (result.ok) await discard.mutateAsync(projectId).catch(() => undefined)
  }

  return (
    <>
      <CanvasReviewDialog
        open={review.open}
        hasServerPlan={hasPlanOps(ops)}
        plan={review.plan}
        planning={review.planning}
        planError={review.planError}
        applyError={review.applyError}
        guardError={review.guardError}
        removals={review.removals}
        applying={review.applying}
        outcome={review.outcome}
        resolved={review.resolved}
        lookupsLoading={review.lookupsLoading}
        onClose={() => {
          review.close()
          onDone()
        }}
        onRetry={review.review}
        onApply={() => void onApply()}
      />
      <StepUpDialog
        scope={review.stepUp.scope}
        onVerified={() => void review.stepUp.onVerified()}
        onCancel={review.stepUp.cancel}
      />
    </>
  )
}

// ref: d61449d61ad8
