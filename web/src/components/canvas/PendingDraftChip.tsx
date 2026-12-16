import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { LayoutGridGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useIsMobile } from '@/hooks/use-mobile'
import { cn } from '@/lib/utils'
import { useExperimentalFeatures } from '../../hooks/useExperimental'
import { nextViewSearch } from '../../lib/viewMode'
import {
  useCanvasDraft,
  useDiscardCanvasDraft,
} from '../../queries/canvasDraft'

// The review dialog and its queries load only when Apply is pressed.
const PendingDraftApply = lazy(() => import('./PendingDraftApply'))

// Drafts live on the server, so this shows on the dashboard too, phones included.
export function PendingDraftChip({
  projectId,
  projectName,
}: {
  projectId: string
  projectName: string
}) {
  const t = useUntypedNamespaceT('canvas')
  const draft = useCanvasDraft(projectId)
  const discard = useDiscardCanvasDraft()
  const isMobile = useIsMobile()
  const canvasOn = useExperimentalFeatures().includes('canvas')
  const [applying, setApplying] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const ops = draft.data?.ops ?? []
  if (ops.length === 0) return null

  return (
    <section
      aria-label={t('pending.label')}
      className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-card px-3 py-2 text-sm"
    >
      <LayoutGridGlassIcon size="1.4em" aria-hidden="true" />
      <p className="mr-auto font-medium" aria-live="polite">
        {t('draft.count', { count: ops.length })}
      </p>
      {canvasOn && !isMobile ? (
        <Link
          to="."
          search={
            ((prev: Record<string, unknown>) =>
              nextViewSearch(prev, 'canvas')) as never
          }
          className={cn(
            buttonVariants({ variant: 'ghost', size: 'sm' }),
            'max-sm:h-11',
          )}
        >
          {t('pending.open')}
        </Link>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="ghost"
        className="max-sm:h-11"
        onClick={() => setConfirming(true)}
      >
        {t('draft.discard')}
      </Button>
      <Button
        type="button"
        size="sm"
        className="max-sm:h-11"
        onClick={() => setApplying(true)}
      >
        {t('pending.apply')}
      </Button>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('pending.discardTitle')}
        description={t('pending.discardBody')}
        confirmLabel={t('draft.discard')}
        tone="destructive"
        pending={discard.isPending}
        error={discard.error ? t('pending.discardFailed') : null}
        onConfirm={() =>
          discard.mutate(projectId, { onSuccess: () => setConfirming(false) })
        }
      />
      {applying ? (
        <Suspense fallback={null}>
          <PendingDraftApply
            projectId={projectId}
            projectName={projectName}
            ops={ops}
            onDone={() => setApplying(false)}
          />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: f8bac6717c15
