import { useEffect, useState } from 'react'
import { RocketGlassIcon, UndoGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { deployPreviewChips } from '../../lib/deployPreview'
import {
  useProjectRun,
  useProjectServices,
  type ProjectRunAction,
  type ProjectRunResponse,
} from '../../queries/projectServices'

const PREVIEW_MAX = 3
const CHIP =
  'inline-flex items-center gap-1 rounded-full border border-border bg-card/95 px-2 py-0.5 text-xs text-muted-foreground'
const PILL = 'rounded-xl border border-border bg-card/95 p-1 shadow-md'

// Deploy all and Roll back all as a floating pill; the plan is previewed before it applies.
export function CanvasRunPills({ projectId }: { projectId: string }) {
  const t = useUntypedNamespaceT('projectServices')
  const services = useProjectServices(projectId)
  const run = useProjectRun(projectId)
  const [action, setAction] = useState<ProjectRunAction | null>(null)
  const [plan, setPlan] = useState<ProjectRunResponse | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [preview, setPreview] = useState<ProjectRunResponse | null>(null)
  // Its own mutation, so the background preview never shows Deploy all as pending.
  const { mutate: dryRun } = useProjectRun(projectId)
  const nodeCount = services.data?.nodes?.length ?? 0

  // One dry run per graph size, so the chips show before the user presses Deploy all.
  useEffect(() => {
    if (nodeCount === 0) return
    dryRun({ action: 'deploy', apply: false }, { onSuccess: setPreview })
  }, [nodeCount, dryRun])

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
  const chips = deployPreviewChips(preview?.plan)
  const shown = chips.slice(0, PREVIEW_MAX)
  return (
    <>
      {preview ? (
        <ul
          aria-label={t('previewLabel')}
          className="mb-1 flex max-w-full flex-wrap items-center justify-center gap-1"
        >
          {chips.length === 0 ? (
            <li className={CHIP}>{t('previewNone')}</li>
          ) : (
            <>
              <li className={CHIP}>
                <RocketGlassIcon className="size-3" aria-hidden="true" />
                {t('previewChanges', { count: chips.length })}
              </li>
              {shown.map((c) => (
                <li key={c.ref} className={cn(CHIP, 'font-medium')}>
                  {c.name}
                  {c.changes.map((ch) => (
                    <span
                      key={ch.kind}
                      className="rounded-full bg-muted px-1.5 font-normal"
                    >
                      {t(`previewChange_${ch.kind}`, { count: ch.count })}
                    </span>
                  ))}
                </li>
              ))}
              {chips.length > shown.length ? (
                <li className={CHIP}>
                  {t('previewMore', { count: chips.length - shown.length })}
                </li>
              ) : null}
            </>
          )}
        </ul>
      ) : null}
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
