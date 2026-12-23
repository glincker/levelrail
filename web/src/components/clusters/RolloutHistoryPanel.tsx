import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RoleGate } from '@/components/ui/RoleGate'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { formatRelative } from '../kit/formatRelative'
import {
  rolloutUndoProblem,
  useRolloutHistory,
  useUndoRollout,
} from '../../queries/clusters'
import type { K8sRevision } from '../../types/clusters'
import { TruncatedText } from '@/components/ui/TruncatedText'

export function RolloutHistoryPanel({
  cluster,
  app,
}: Readonly<{ cluster: string; app: string }>) {
  const { t } = useTranslation('clusters')
  const history = useRolloutHistory(cluster, app, true)
  const undo = useUndoRollout(cluster, app)
  const [target, setTarget] = useState<K8sRevision | null>(null)
  const problem = rolloutUndoProblem(undo.error)

  return (
    <section
      aria-label={t('rollout.title')}
      className="mt-1 flex flex-col gap-1 rounded-md border border-border bg-muted/30 p-2"
    >
      <h3 className="text-xs font-semibold text-muted-foreground uppercase">
        {t('rollout.title')}
      </h3>
      {history.isPending ? (
        <Skeleton className="h-5 w-full" />
      ) : history.isError ? (
        <p className="text-sm text-destructive">{t('rollout.loadFailed')}</p>
      ) : history.data.revisions.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('rollout.empty')}</p>
      ) : (
        <ul className="divide-y divide-border">
          {history.data.revisions.map((r) => (
            <li
              key={r.revision}
              className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1 text-sm"
            >
              <span className="font-medium tabular-nums">
                {t('rollout.revision', { n: r.revision })}
              </span>
              {r.current ? (
                <Badge variant="success">{t('rollout.current')}</Badge>
              ) : null}
              <TruncatedText
                as="span"
                text={r.image}
                className="min-w-0 flex-1 basis-40 truncate font-mono text-xs text-muted-foreground"
              />
              <span className="text-xs text-muted-foreground">
                {formatRelative(r.created)}
              </span>
              <span className="text-xs text-muted-foreground tabular-nums">
                {t('rollout.ready', { count: r.ready_replicas })}
              </span>
              {r.current ? null : (
                <RoleGate ability="root">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    aria-label={t('rollout.undoNamed', { n: r.revision })}
                    onClick={() => {
                      undo.reset()
                      setTarget(r)
                    }}
                  >
                    {t('rollout.undo')}
                  </Button>
                </RoleGate>
              )}
            </li>
          ))}
        </ul>
      )}
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) setTarget(null)
        }}
        tone="destructive"
        title={t('rollout.confirmTitle', { n: target?.revision ?? 0 })}
        description={t('rollout.confirmDescription', {
          app,
          image: target?.image ?? '',
        })}
        confirmLabel={t('rollout.confirm')}
        pendingLabel={t('rollout.pending')}
        pending={undo.isPending}
        error={
          problem
            ? t(`rollout.problem.${problem}`)
            : (undo.error?.message ?? null)
        }
        focusCancel
        onConfirm={() => {
          if (!target) return
          undo.mutate(target.revision, {
            onSuccess: () => {
              setTarget(null)
              toast.add({
                title: t('rollout.done', { n: target.revision }),
                type: 'success',
              })
            },
          })
        }}
      />
    </section>
  )
}
