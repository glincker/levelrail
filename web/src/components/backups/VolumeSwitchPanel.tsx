import { useEffect, useId, useRef, useState } from 'react'
import {
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  VolumeSwitchError,
  planVolumeSwitch,
  reversePlan,
  runVolumeSwitch,
  type VolumeSwitchPlan,
  type VolumeSwitchResult,
} from '../../lib/volumeSwitch'
import { appKeys } from '../../queries/apps'
import { backupCoverageKeys } from '../../queries/backupCoverage'
import { volumeCloneRestoreListQueryOptions } from '../../queries/volumeCloneRestore'

const RESTORE_POLL_MS = 3_000

function refresh(queryClient: QueryClient, app: string) {
  void queryClient.invalidateQueries({ queryKey: appKeys.detail(app) })
  void queryClient.invalidateQueries({ queryKey: backupCoverageKeys.all })
}

interface PanelProps {
  app: string
  volume: string
  /** Docker name of the restored volume. */
  restored: string
  /** The restore attempt to wait for; its own row decides when the switch is offered. */
  restoreId: string
  onClose: () => void
  onSwitched?: () => void
}

/** Offers to mount a restored volume in place of the current one, and to go back afterwards. */
export function VolumeSwitchPanel({
  app,
  volume,
  restored,
  restoreId,
  onClose,
  onSwitched,
}: PanelProps) {
  const { t } = useTranslation('backups')
  const queryClient = useQueryClient()
  const [side, setSide] = useState<'old' | 'restored'>('old')
  const [result, setResult] = useState<VolumeSwitchResult>()
  const [acknowledged, setAcknowledged] = useState(false)
  const ackId = useId()

  // Refreshing drops the old volume's row, and this panel with it, so wait until it closes.
  const open = useRef(true)
  const stale = useRef(false)
  useEffect(() => {
    open.current = true
    return () => {
      open.current = false
      if (stale.current) refresh(queryClient, app)
    }
  }, [queryClient, app])

  const done = (status?: string) =>
    status === 'succeeded' || status === 'failed'
  const options = volumeCloneRestoreListQueryOptions(app, volume)
  const history = useQuery({
    ...options,
    // After the switch the old volume is detached and its history is gone.
    enabled: (query) =>
      !done(query.state.data?.find((r) => r.id === restoreId)?.status),
    refetchInterval: (query) =>
      done(query.state.data?.find((r) => r.id === restoreId)?.status)
        ? false
        : RESTORE_POLL_MS,
  })
  const attempt = history.data?.find((r) => r.id === restoreId)

  const plan = useQuery({
    queryKey: ['volume-switch', app, volume, restored],
    queryFn: () => planVolumeSwitch(app, volume, restored),
    enabled: attempt?.status === 'succeeded' && side === 'old',
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })

  const change = useMutation({
    meta: { errorToast: false },
    mutationFn: (back: boolean) => {
      if (!plan.data) throw new Error('no plan')
      return runVolumeSwitch(
        back && result ? reversePlan(plan.data, result) : plan.data,
      )
    },
    onSuccess: (outcome, back) => {
      setResult(outcome)
      setSide(back ? 'old' : 'restored')
      onSwitched?.()
      if (open.current) stale.current = true
      else refresh(queryClient, app)
    },
  })

  // Leaving halfway would skip the steps that put things back.
  const busy = change.isPending
  useEffect(() => {
    if (!busy) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
    }
  }, [busy])

  function message(err: unknown): string {
    if (!(err instanceof VolumeSwitchError)) {
      return err instanceof Error ? err.message : ''
    }
    const { from, to, name, cause, paused } = err.details
    const text = t(`useRestored.refused.${err.reason}`, {
      app,
      name: name ?? restored,
      from,
      to,
      detail: message(cause),
    }).trim()
    return paused
      ? `${text} ${t('useRestored.pausedSchedule', { volume: paused })}`
      : text
  }

  const failure = change.error ?? plan.error ?? history.error
  const p = plan.data
  const current = (of: VolumeSwitchPlan) =>
    side === 'restored' ? of.to : of.from

  return (
    <div className="space-y-3 text-sm" aria-live="polite">
      {attempt?.status === 'failed' ? (
        <p className="text-destructive">
          {t('useRestored.restoreFailed', { error: attempt.error ?? '' })}
        </p>
      ) : null}
      {!done(attempt?.status) && !history.error ? (
        <p className="text-muted-foreground">
          {t('useRestored.restoring', { name: restored })}
        </p>
      ) : null}
      {attempt?.status === 'succeeded' && plan.isPending ? (
        <p className="text-muted-foreground">{t('useRestored.checking')}</p>
      ) : null}

      {p && !result ? (
        <>
          <p className="text-foreground">
            {t('useRestored.explain', { app, path: p.path })}
          </p>
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
            <dt className="text-muted-foreground">{t('useRestored.now')}</dt>
            <dd className="font-mono break-all">{p.from}</dd>
            <dt className="text-muted-foreground">{t('useRestored.after')}</dt>
            <dd className="font-mono break-all">{p.to}</dd>
          </dl>
          <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
            <li>{t('useRestored.kept', { from: p.from })}</li>
            <li>{t('useRestored.lost', { from: p.from })}</li>
            {p.hasSchedule ? (
              <li>{t('useRestored.schedule', { from: p.from })}</li>
            ) : null}
          </ul>
          {p.schedulePaused ? (
            <p className="text-tone-warning">
              {t('useRestored.copyPaused', { from: p.from, to: p.to })}
            </p>
          ) : null}
          <p className="text-tone-warning">
            {t('useRestored.declared', { from: p.from, to: p.to })}
          </p>
          <label htmlFor={ackId} className="flex items-start gap-2">
            <Checkbox
              id={ackId}
              className="mt-0.5"
              checked={acknowledged}
              onCheckedChange={(checked) => {
                setAcknowledged(checked)
              }}
            />
            <span>{t('useRestored.ackDeclared', { from: p.from })}</span>
          </label>
        </>
      ) : null}

      {p && result ? (
        <>
          {result.verified ? (
            <p className="font-medium text-foreground">
              {t('useRestored.switched', { app, name: current(p) })}
            </p>
          ) : (
            <p role="alert" className="text-tone-warning">
              {t('useRestored.unverified', { app, name: current(p) })}
            </p>
          )}
          {result.scheduleMoved && result.schedulePaused ? (
            <p className="text-tone-warning">
              {t('useRestored.copyPaused', { from: p.from, to: p.to })}
            </p>
          ) : null}
          {result.scheduleMoved ? null : (
            <p role="alert" className="text-destructive">
              {side === 'restored'
                ? t('useRestored.scheduleNotCopied', { from: p.from, to: p.to })
                : t('useRestored.pausedSchedule', { volume: p.from })}
            </p>
          )}
          {side === 'restored' ? (
            <p className="text-muted-foreground">
              {t('useRestored.backLater', { from: p.from, path: p.path })}
            </p>
          ) : null}
        </>
      ) : null}

      {busy ? (
        <p className="text-muted-foreground">
          {t('useRestored.working', { app })}
        </p>
      ) : null}
      {failure ? (
        <p role="alert" className="text-destructive">
          {message(failure)}
        </p>
      ) : null}

      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={onClose}
        >
          {t('useRestored.close')}
        </Button>
        {p && side === 'restored' ? (
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => {
              change.mutate(true)
            }}
          >
            {t('useRestored.goBack')}
          </Button>
        ) : null}
        {p && !result ? (
          <Button
            type="button"
            disabled={busy || !acknowledged}
            onClick={() => {
              change.mutate(false)
            }}
          >
            {t('useRestored.confirm')}
          </Button>
        ) : null}
      </ModalFooter>
    </div>
  )
}

/** The panel in its own modal, for a restore that finished earlier. */
export function VolumeSwitchDialog(props: PanelProps) {
  const { t } = useTranslation('backups')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) props.onClose()
      }}
      size="sm"
      title={t('useRestored.title')}
      subtitle={`${props.app}/${props.volume}`}
      focusBody
    >
      <VolumeSwitchPanel {...props} />
    </ModalShell>
  )
}

// ref: a2fc834015b9
