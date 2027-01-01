import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import {
  MinusGlassIcon,
  PlusGlassIcon,
  RotateCcwGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '../hooks/useAbilities'
import { fetchApp, useRestartApp, useUpdateApp } from '../queries/apps'
import { invalidateAppGroup } from '../queries/appGroup'
import type { AppDetail } from '../types/appDetail'
import { ConnectionBudgetWarning } from './ConnectionBudgetWarning'

// Per-service replica stepper and restart for a multi-service group row.
// Scale refetches the service (PUT is a full replace) so a stale group copy
// never overwrites newer fields; the server alone validates the range.
export function ServiceActions({
  svc,
  appName,
}: {
  svc: AppDetail
  appName: string
}) {
  const { t } = useTranslation('appServices')
  const queryClient = useQueryClient()
  const { can } = useAbilities()
  const canDeploy = can('deploy')
  const errId = useId()
  // 0 means "server default", so the stepper starts from 1.
  const current = svc.replicas || 1
  const [draft, setDraft] = useState(String(current))
  const valid = /^\d+$/.test(draft) && Number(draft) >= 1
  const next = valid ? Number(draft) : current
  const invalidId = useId()
  const [error, setError] = useState<string | null>(null)
  const [confirm, setConfirm] = useState(false)
  const update = useUpdateApp(svc.name, { inlineError: true })
  const restart = useRestartApp()
  const readOnlyTitle = canDeploy ? undefined : t('readOnly')

  async function apply() {
    setError(null)
    try {
      const fresh = await fetchApp(svc.name)
      await update.mutateAsync({ name: fresh.name, replicas: next })
      await invalidateAppGroup(queryClient, appName)
    } catch (e) {
      setError(e instanceof Error ? e.message : t('scaleFailed'))
    }
  }

  function runRestart() {
    restart.mutate(svc.name, {
      onSuccess: () => {
        setConfirm(false)
        void invalidateAppGroup(queryClient, appName)
      },
    })
  }

  return (
    <div className="relative z-10 flex flex-col gap-1">
      {canDeploy ? (
        <ConnectionBudgetWarning
          appName={svc.name}
          current={current}
          replicas={next}
        />
      ) : null}
      <div className="flex flex-wrap items-center gap-1" title={readOnlyTitle}>
        <Button
          type="button"
          variant="outline"
          size="icon-xs"
          className="max-sm:size-11"
          aria-label={t('decrease', { name: svc.name })}
          disabled={!canDeploy || update.isPending || next <= 1}
          onClick={() => setDraft(String(next - 1))}
        >
          <MinusGlassIcon aria-hidden="true" />
        </Button>
        <input
          type="number"
          inputMode="numeric"
          aria-label={`${t('replicas')} ${svc.name}`}
          aria-describedby={!valid ? invalidId : error ? errId : undefined}
          aria-invalid={!valid || error ? true : undefined}
          value={draft}
          disabled={!canDeploy || update.isPending}
          onChange={(e) => setDraft(e.target.value)}
          className="h-6 w-12 max-sm:h-11 max-sm:w-14 rounded-md border border-input bg-transparent px-1 text-center text-xs tabular-nums"
        />
        <Button
          type="button"
          variant="outline"
          size="icon-xs"
          className="max-sm:size-11"
          aria-label={t('increase', { name: svc.name })}
          disabled={!canDeploy || update.isPending}
          onClick={() => setDraft(String(next + 1))}
        >
          <PlusGlassIcon aria-hidden="true" />
        </Button>
        <Button
          type="button"
          size="xs"
          className="max-sm:h-11"
          disabled={
            !canDeploy || update.isPending || !valid || next === current
          }
          onClick={() => void apply()}
        >
          {update.isPending ? t('applying') : t('apply')}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="icon-xs"
          className="max-sm:size-11"
          aria-label={t('restart', { name: svc.name })}
          title={readOnlyTitle ?? t('restart', { name: svc.name })}
          disabled={!canDeploy}
          onClick={() => setConfirm(true)}
        >
          <RotateCcwGlassIcon aria-hidden="true" />
        </Button>
      </div>
      {!valid ? (
        <p id={invalidId} role="alert" className="text-destructive text-xs">
          {t('replicasInvalid')}
        </p>
      ) : null}
      {error ? (
        <p id={errId} role="alert" className="text-destructive text-xs">
          {error}
        </p>
      ) : null}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={t('restartTitle', { name: svc.name })}
        description={t('restartBody')}
        confirmLabel={t('restartConfirm')}
        pendingLabel={t('restarting')}
        pending={restart.isPending}
        error={restart.isError ? restart.error.message : null}
        onConfirm={runRestart}
      />
    </div>
  )
}
