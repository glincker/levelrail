import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useCanDeploy } from '../../hooks/useCanDeploy'
import { useApplyDiagnosisFix, useDiagnosis } from '../../queries/diagnosis'

const MEMORY_FIELD = 'resources.memory_bytes'
const MIB = 1024 * 1024

const toMiB = (bytes: string) => Math.floor(Number(bytes) / MIB)

/** Applies the diagnosis memory patch in place; children show when there is none. */
export function RaiseMemoryButton({
  app,
  children,
}: Readonly<{ app: string; children: ReactNode }>) {
  const { t } = useTranslation('healthFix')
  const canDeploy = useCanDeploy()
  const { data } = useDiagnosis(app, undefined, canDeploy)
  const apply = useApplyDiagnosisFix(app)
  const [open, setOpen] = useState(false)

  const fix = data?.causes
    ?.flatMap((c) => c.fixes)
    .find(
      (f) =>
        f.kind === 'patch' && f.changes.some((c) => c.field === MEMORY_FIELD),
    )
  const change = fix?.changes.find((c) => c.field === MEMORY_FIELD)
  if (!canDeploy || !fix || !change) return children
  const from = toMiB(change.from)
  const to = toMiB(change.to)

  return (
    <>
      <Button
        type="button"
        size="sm"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('memory.button', { size: to })}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(next) => {
          if (!next) apply.reset()
          setOpen(next)
        }}
        title={t('memory.title', { app })}
        description={t('memory.description', { from, to })}
        confirmLabel={t('memory.confirm')}
        pendingLabel={t('memory.pending')}
        pending={apply.isPending}
        error={apply.error?.message ?? null}
        onConfirm={() => {
          apply.mutate(
            { fix, inputs: {}, redeploy: Boolean(fix.redeploy) },
            {
              onSuccess: () => {
                setOpen(false)
                toast.add({
                  title: t('memory.done', { size: to }),
                  type: 'success',
                })
              },
            },
          )
        }}
      />
    </>
  )
}

// ref: 789c284f15d0
