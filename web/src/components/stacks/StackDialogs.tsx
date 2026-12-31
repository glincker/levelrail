import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { formatAbsolute } from '../../lib/dateFormat'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import {
  stackRollbackPlanQueryOptions,
  useDeleteStack,
  useRollbackStack,
} from '../../queries/stacks'
import { ChangeList } from './StackDiffView'
import type { StackDeleteMode, StackDeleteResult } from '../../types/stacks'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'

const KEEP_KEY = 'stacks.revision_keep'

export function RollbackDialog({
  name,
  revision,
  restore = false,
  onClose,
}: Readonly<{
  name: string
  revision: number | null
  // Re-applying the declared revision over drift, not going back to an older one.
  restore?: boolean
  onClose: () => void
}>) {
  const { t } = useTranslation('stacks')
  const wording = restore ? 'restore' : 'rollback'
  const rollback = useRollbackStack(name)
  const [error, setError] = useState<string | null>(null)
  const plan = useQuery(stackRollbackPlanQueryOptions(name, revision))
  const settings = useRuntimeSettings([KEEP_KEY]).data?.settings
  const keep = Array.isArray(settings)
    ? settings.find((x) => x.key === KEEP_KEY)?.value
    : undefined

  function confirm() {
    if (revision === null) return
    setError(null)
    const planHash = restore ? plan.data?.plan_hash : undefined
    rollback.mutate(
      { revision, planHash },
      {
        onSuccess: (res) => {
          if (res.pending_approval) {
            toast.add({
              title: t('rollback.pendingApproval', {
                number: res.revision.number,
              }),
              description: res.expires_at
                ? t('approval.expires', {
                    when: formatAbsolute(res.expires_at),
                  })
                : undefined,
              type: 'info',
            })
            onClose()
            return
          }
          toast.add({
            title: t(`${wording}.done`, { number: revision }),
            description: t('rollback.doneStatus', {
              number: res.revision.number,
              status: t(`status.${res.revision.status}`),
            }),
            type: res.revision.status === 'applied' ? 'success' : 'warning',
          })
          onClose()
        },
        onError: (e) => {
          setError(e.message)
        },
      },
    )
  }

  return (
    <ConfirmDialog
      open={revision !== null}
      onOpenChange={(open) => {
        if (!open) {
          setError(null)
          onClose()
        }
      }}
      title={t(`${wording}.title`, { number: revision ?? 0 })}
      description={t(`${wording}.description`, {
        number: revision ?? 0,
        name,
      })}
      consequences={[t('rollback.secretsNote'), t('rollback.dataNote')]}
      confirmLabel={t(`${wording}.confirm`)}
      pendingLabel={t(`${wording}.pending`)}
      pending={rollback.isPending}
      confirmDisabled={!plan.isSuccess}
      error={error}
      onConfirm={confirm}
    >
      <div className="space-y-2" aria-live="polite">
        <p className="text-xs font-medium">{t('rollback.planTitle')}</p>
        {plan.isPending ? (
          <p className="text-xs text-muted-foreground">
            {t('rollback.planLoading')}
          </p>
        ) : plan.isError ? (
          <LoadError error={plan.error} onRetry={() => void plan.refetch()} />
        ) : plan.data.changes.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('rollback.planEmpty')}
          </p>
        ) : (
          <ChangeList changes={plan.data.changes} />
        )}
        {keep === undefined ? null : (
          <p className="text-xs text-muted-foreground">
            {t('rollback.keepHint', { keep: Number(keep) })}
          </p>
        )}
      </div>
    </ConfirmDialog>
  )
}

// Destroy is root-only on the server; non-admins only see the forget choice.
export function DeleteStackDialog({
  name,
  open,
  isRoot,
  onClose,
  onDeleted,
}: Readonly<{
  name: string
  open: boolean
  isRoot: boolean
  onClose: () => void
  onDeleted: () => void
}>) {
  const { t } = useTranslation('stacks')
  const remove = useDeleteStack(name)
  const [mode, setMode] = useState<StackDeleteMode>('forget')
  const [error, setError] = useState<string | null>(null)
  const [result, setResult] = useState<StackDeleteResult | null>(null)
  const modes: StackDeleteMode[] = isRoot ? ['forget', 'destroy'] : ['forget']
  const active: StackDeleteMode = isRoot ? mode : 'forget'

  function confirm() {
    setError(null)
    remove.mutate(active, {
      onSuccess: (res) => {
        if (res.failed?.length || res.data_kept?.length) {
          setResult(res)
          return
        }
        toast.add({ title: t('delete.done', { name }), type: 'success' })
        onDeleted()
      },
      onError: (e) => {
        setError(e.message)
      },
    })
  }

  if (result) {
    const failed = Boolean(result.failed?.length)
    const close = () => {
      setResult(null)
      if (failed) onClose()
      else onDeleted()
    }
    return (
      <DeleteResult name={name} result={result} open={open} onClose={close} />
    )
  }

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          setError(null)
          onClose()
        }
      }}
      title={t('delete.title', { name })}
      description={t('delete.description')}
      tone="destructive"
      confirmLabel={t('delete.confirm')}
      pendingLabel={t('delete.pending')}
      pending={remove.isPending}
      requireTyped={active === 'destroy' ? name : undefined}
      error={error}
      onConfirm={confirm}
    >
      <fieldset className="space-y-2">
        <legend className="sr-only">{t('delete.description')}</legend>
        {modes.map((m) => (
          <label
            key={m}
            className="flex cursor-pointer items-start gap-2 rounded-lg border border-border p-2 has-checked:border-ring"
          >
            <input
              type="radio"
              name="stack-delete-mode"
              className="mt-1"
              checked={active === m}
              onChange={() => {
                setMode(m)
              }}
            />
            <span className="space-y-0.5">
              <span className="block text-sm font-medium">
                {t(`delete.${m}`)}
              </span>
              <span className="block text-xs text-muted-foreground">
                {t(`delete.${m}Hint`)}
              </span>
            </span>
          </label>
        ))}
      </fieldset>
    </ConfirmDialog>
  )
}

// What a destroy actually did, by resource name, so a partial result is never hidden.
function DeleteResult({
  name,
  result,
  open,
  onClose,
}: Readonly<{
  name: string
  result: StackDeleteResult
  open: boolean
  onClose: () => void
}>) {
  const { t } = useTranslation('stacks')
  const failed = Boolean(result.failed?.length)
  const groups = [
    { key: 'failed', items: result.failed },
    { key: 'kept', items: result.data_kept },
    { key: 'destroyed', items: result.destroyed },
  ] as const
  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="sm"
      title={t(failed ? 'delete.partialTitle' : 'delete.done', { name })}
      subtitle={failed ? t('delete.partialHint') : undefined}
    >
      <div className="space-y-3">
        {groups.map(({ key, items }) =>
          items?.length ? (
            <section key={key} className="space-y-1">
              <h3 className="text-sm font-medium">
                {t(`delete.result.${key}`)}
              </h3>
              <ul className="space-y-0.5 font-mono text-xs wrap-anywhere text-muted-foreground">
                {items.map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
              {key === 'kept' ? (
                <p className="text-xs text-muted-foreground">
                  {t('delete.keptWhy')}
                </p>
              ) : null}
            </section>
          ) : null,
        )}
        <ModalFooter>
          <Button type="button" onClick={onClose}>
            {t('delete.close')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
