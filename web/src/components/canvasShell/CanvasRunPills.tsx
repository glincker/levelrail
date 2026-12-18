import { useState } from 'react'
import { RocketGlassIcon, UndoGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import {
  useProjectRun,
  useProjectServices,
  type ProjectRunAction,
  type ProjectRunResponse,
} from '../../queries/projectServices'

const PILL =
  'rounded-xl border border-border bg-card/95 p-1 shadow-md backdrop-blur supports-[backdrop-filter]:bg-card/80'

// Deploy all and Roll back all as a floating pill; the plan is previewed before it applies.
export function CanvasRunPills({ projectId }: { projectId: string }) {
  const t = useUntypedNamespaceT('projectServices')
  const services = useProjectServices(projectId)
  const run = useProjectRun(projectId)
  const [action, setAction] = useState<ProjectRunAction | null>(null)
  const [plan, setPlan] = useState<ProjectRunResponse | null>(null)
  const [error, setError] = useState<string | null>(null)

  if ((services.data?.nodes ?? []).length === 0) return null

  const close = () => {
    setAction(null)
    setPlan(null)
    setError(null)
  }
  const start = (next: ProjectRunAction) => {
    setAction(next)
    setPlan(null)
    setError(null)
    run.mutate(
      { action: next, apply: false },
      { onSuccess: setPlan, onError: (e) => setError(e.message) },
    )
  }
  const confirm = () => {
    if (!action) return
    run.mutate(
      { action, apply: true },
      {
        onSuccess: (res) => {
          const result = res.result
          toast.add(
            result?.ok
              ? {
                  title: t('resultOk', { count: result.steps?.length ?? 0 }),
                  type: 'success',
                }
              : {
                  title: t('resultFailed', { name: result?.failed ?? '' }),
                  type: 'error',
                },
          )
          close()
        },
        onError: (e) => setError(e.message),
      },
    )
  }

  const steps = plan?.plan ?? []
  return (
    <>
      <div role="group" aria-label={t('title')} className={PILL}>
        <Button size="sm" variant="ghost" onClick={() => start('deploy')}>
          <RocketGlassIcon className="size-4" aria-hidden="true" />
          {t('deployAll')}
        </Button>
        <Button size="sm" variant="ghost" onClick={() => start('rollback')}>
          <UndoGlassIcon className="size-4" aria-hidden="true" />
          {t('rollbackAll')}
        </Button>
      </div>
      <ConfirmDialog
        open={action !== null}
        onOpenChange={(o) => {
          if (!o) close()
        }}
        title={t(action === 'rollback' ? 'rollbackTitle' : 'deployTitle')}
        description={t('planHint')}
        confirmLabel={t(action === 'rollback' ? 'rollbackAll' : 'deployAll')}
        pendingLabel={t('applying')}
        pending={run.isPending && plan !== null}
        confirmDisabled={plan === null}
        tone={action === 'rollback' ? 'destructive' : 'default'}
        error={error}
        onConfirm={confirm}
      >
        {plan === null && !error ? (
          <p className="text-sm text-muted-foreground">{t('planLoading')}</p>
        ) : (
          <ol className="space-y-1 text-sm" aria-label={t('planLabel')}>
            {steps.map((s) => (
              <li key={s.ref} className="flex items-center gap-2">
                <span className="w-5 text-muted-foreground tabular-nums">
                  {s.level + 1}
                </span>
                <span className="font-medium">{s.name}</span>
                <span className="text-xs text-muted-foreground">
                  {t(`kind.${s.kind}`, { defaultValue: s.kind })} ·{' '}
                  {t(`step.${s.action}`, { defaultValue: s.action })}
                </span>
              </li>
            ))}
          </ol>
        )}
      </ConfirmDialog>
    </>
  )
}

// ref: 73a8924e9ab4
