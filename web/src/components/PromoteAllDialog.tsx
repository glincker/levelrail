import { LoadError } from '@/components/LoadError'
import { Suspense, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PromoteSbomLink } from './PromoteSbomLink'
import { RocketGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import {
  promotePreviewQueryOptions,
  useApproveBatch,
  usePromoteEnvironment,
} from '../queries/environmentPromote'
import type { PromoteAppPlan, PromoteResult } from '../queries/promote'
import { isStepUpRequired } from '../queries/envProtection'
import { useStepUpGate } from '../hooks/useStepUpGate'
import { StepUpDialog } from './env/StepUpDialog'
import {
  ScheduleDeployField,
  type ScheduleDeployValue,
} from './deploy/ScheduleDeployField'
import {
  defaultScheduleWhen,
  validateScheduleAt,
  type ScheduleAtError,
} from '../lib/scheduleAt'

// Result rows that need the operator come first.
const RESULT_ORDER = [
  'failed',
  'blocked',
  'unmatched',
  'pending_approval',
  'scheduled',
  'promoted',
  'unchanged',
]

function resultRank(status: string): number {
  const at = RESULT_ORDER.indexOf(status)
  return at === -1 ? RESULT_ORDER.length : at
}

// Warnings are env contract key names only, never values.
export function PromoteAllRow({
  plan: a,
  linkTarget,
  onNavigate,
}: {
  plan: PromoteAppPlan
  /** Links the app name to the target app's deploys (results only). */
  linkTarget?: boolean
  onNavigate?: () => void
}) {
  const { t } = useTranslation('deploys')
  return (
    <li className="flex flex-wrap items-center gap-2">
      {linkTarget && a.target_app ? (
        <Link
          to="/apps/$name/deploys"
          params={{ name: a.target_app }}
          onClick={onNavigate}
          className="font-mono text-xs underline underline-offset-4"
        >
          {a.target_app}
        </Link>
      ) : (
        <span className="font-mono text-xs">{a.source_app}</span>
      )}
      <Badge variant="outline">{a.status}</Badge>
      <span className="truncate font-mono text-xs text-muted-foreground">
        {a.from_image || '(none)'} to {a.to_image || '(none)'}
      </span>
      {a.reason ? (
        <span className="text-xs text-muted-foreground">{a.reason}</span>
      ) : null}
      {a.warnings && a.warnings.length > 0 ? (
        <Badge variant="warning" className="font-mono">
          {t('promoteAll.contractWarning', { keys: a.warnings.join(', ') })}
        </Badge>
      ) : null}
      <PromoteSbomLink href={a.sbom_url} />
    </li>
  )
}

// Promotes every app of environment `from` into `to`. The preview is only
// fetched while the dialog is open.
export function PromoteAllDialog({
  projectId,
  from,
  to,
  fromName,
  toName,
}: {
  projectId: string
  from: string
  to: string
  fromName: string
  toName: string
}) {
  const { t } = useTranslation('deploys')
  const [open, setOpen] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const [includeEnv, setIncludeEnv] = useState(false)
  const [result, setResult] = useState<PromoteResult | null>(null)
  const [schedule, setSchedule] = useState<ScheduleDeployValue>(() => ({
    enabled: false,
    when: defaultScheduleWhen(Date.now()),
  }))
  const [scheduleError, setScheduleError] = useState<ScheduleAtError | null>(
    null,
  )
  const preview = useQuery(
    promotePreviewQueryOptions(projectId, from, to, open),
  )
  const promote = usePromoteEnvironment(projectId)
  const approve = useApproveBatch()
  const verifiedApps = useRef<string[]>([])
  // Every pending app needs its own step-up, so the gate walks them one by one.
  const gate = useStepUpGate((err) => {
    // Other failures already show through approve.isError below.
    if (!isStepUpRequired(err) || !result) return
    const next = nextUnverifiedApp(result)
    if (next)
      void gate.guard({ action: 'manage', app: next }, runApprove(result))
  })
  const data = preview.data
  const needsConfirm = data?.needs_confirmation === true
  const hasChanges = (data?.changed ?? 0) > 0
  const canRun = hasChanges && (!needsConfirm || confirm) && !promote.isPending

  function nextUnverifiedApp(r: PromoteResult): string | undefined {
    return r.apps
      .filter((a) => a.status === 'pending_approval')
      .map((a) => a.target_app)
      .find((app) => !verifiedApps.current.includes(app))
  }

  function runApprove(r: PromoteResult) {
    return async () => {
      await approve.mutateAsync(r.batch_id)
    }
  }

  function startApprove(r: PromoteResult) {
    const first = nextUnverifiedApp(r)
    void gate.guard({ action: 'manage', app: first ?? '' }, runApprove(r))
  }

  function handleRun() {
    let runAt: string | undefined
    if (schedule.enabled) {
      const { error, iso } = validateScheduleAt(schedule.when, Date.now())
      setScheduleError(error)
      if (error) return
      runAt = iso
    }
    promote.mutate(
      {
        from,
        to,
        confirm,
        include_env: includeEnv,
        force: false,
        run_at: runAt,
      },
      { onSuccess: setResult },
    )
  }

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setConfirm(false)
      setIncludeEnv(false)
      setResult(null)
      setSchedule({ enabled: false, when: defaultScheduleWhen(Date.now()) })
      setScheduleError(null)
      promote.reset()
      approve.reset()
      verifiedApps.current = []
    }
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="md"
      trigger={
        <DialogTrigger render={<Button size="sm" />}>
          <RocketGlassIcon className="size-5" data-icon="inline-start" />
          {t('promoteAll.button')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('promoteAll.title', { from: fromName, to: toName })}
          </DialogTitle>
          <DialogDescription>{t('promoteAll.description')}</DialogDescription>
        </ModalHeader>

        {result ? (
          <div role="status" className="space-y-2 text-sm">
            {result.scheduled ? (
              <p>
                {t('promoteAll.scheduled', { count: result.scheduled })}{' '}
                <span className="text-muted-foreground">
                  {t('promoteAll.scheduledHint')}
                </span>
              </p>
            ) : (
              <p>{t('promoteAll.done', { count: result.promoted })}</p>
            )}
            <ul className="max-h-60 space-y-1 overflow-auto">
              {[...result.apps]
                .sort((a, b) => resultRank(a.status) - resultRank(b.status))
                .map((a) => (
                  <PromoteAllRow
                    key={`${a.source_app}-${a.target_app}`}
                    plan={a}
                    linkTarget
                    onNavigate={() => {
                      handleOpenChange(false)
                    }}
                  />
                ))}
            </ul>
            {result.pending > 0 ? (
              <div className="flex flex-wrap items-center gap-2">
                <Badge variant="warning">
                  {t('promoteAll.pending', { count: result.pending })}
                </Badge>
                <span className="font-mono text-xs text-muted-foreground">
                  {t('promoteAll.batch', { id: result.batch_id })}
                </span>
                <Button
                  size="sm"
                  variant="outline"
                  disabled={approve.isPending || approve.isSuccess}
                  onClick={() => {
                    startApprove(result)
                  }}
                >
                  {approve.isSuccess
                    ? t('promoteAll.approved')
                    : t('promoteAll.approve')}
                </Button>
              </div>
            ) : null}
            {approve.isError ? (
              <p role="alert" className="text-destructive">
                {approve.error.message}
              </p>
            ) : null}
          </div>
        ) : preview.isError ? (
          <LoadError
            error={preview.error}
            onRetry={() => void preview.refetch()}
          />
        ) : data === undefined ? (
          <p className="text-sm text-muted-foreground">
            {t('promoteAll.loading')}
          </p>
        ) : (
          <div className="space-y-3">
            {data.apps.length === 0 || !hasChanges ? (
              <p className="text-sm text-muted-foreground">
                {t('promoteAll.nothing')}
              </p>
            ) : (
              <ul className="max-h-60 space-y-1 overflow-auto text-sm">
                {data.apps.map((a) => (
                  <PromoteAllRow
                    key={`${a.source_app}-${a.target_app}`}
                    plan={a}
                  />
                ))}
              </ul>
            )}
            {data.needs_approval ? (
              <p className="text-xs text-muted-foreground">
                {t(
                  schedule.enabled
                    ? 'promoteAll.scheduleApproval'
                    : 'promoteAll.needsApproval',
                )}
              </p>
            ) : null}
            {data.env_diff.length > 0 ? (
              <div className="flex items-center gap-2">
                <Checkbox
                  id="promote-include-env"
                  checked={includeEnv}
                  onCheckedChange={(v) => {
                    setIncludeEnv(v === true)
                  }}
                />
                <Label htmlFor="promote-include-env" className="text-sm">
                  {t('promoteAll.includeEnv', { count: data.env_diff.length })}
                </Label>
              </div>
            ) : null}
            {data.env_diff.length > 0 ? (
              <ul
                aria-label={t('promoteAll.envKeys')}
                className="max-h-24 space-y-0.5 overflow-auto font-mono text-xs"
              >
                {data.env_diff.map((e) => (
                  <li key={e.key} className="break-all">
                    {e.key}{' '}
                    <span className="text-muted-foreground">{e.status}</span>
                  </li>
                ))}
              </ul>
            ) : null}
            {hasChanges ? (
              <Suspense fallback={null}>
                <ScheduleDeployField
                  value={schedule}
                  error={scheduleError}
                  onChange={(next) => {
                    setSchedule(next)
                    setScheduleError(null)
                  }}
                />
                {schedule.enabled ? (
                  <p className="pl-6 text-xs text-muted-foreground">
                    {t('promoteAll.scheduleNote')}
                  </p>
                ) : null}
              </Suspense>
            ) : null}
            {needsConfirm ? (
              <div className="flex items-center gap-2">
                <Checkbox
                  id="promote-confirm"
                  checked={confirm}
                  onCheckedChange={(v) => {
                    setConfirm(v === true)
                  }}
                />
                <Label htmlFor="promote-confirm" className="text-sm">
                  {t('promoteAll.confirm', { to: toName })}
                </Label>
              </div>
            ) : null}
            {promote.isError ? (
              <p role="alert" className="text-sm text-destructive">
                {promote.error.message}
              </p>
            ) : null}
          </div>
        )}

        <StepUpDialog
          scope={gate.pending?.scope ?? null}
          description={t('promoteAll.stepUpReason', {
            app: gate.pending?.scope.app ?? '',
          })}
          onVerified={() => {
            if (gate.pending) verifiedApps.current.push(gate.pending.scope.app)
            void gate.onVerified()
          }}
          onCancel={gate.cancel}
        />
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {result ? t('promoteAll.close') : t('promoteAll.cancel')}
          </Button>
          {result ? null : (
            <Button type="button" disabled={!canRun} onClick={handleRun}>
              {t(
                schedule.enabled ? 'promoteAll.scheduleRun' : 'promoteAll.run',
              )}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
