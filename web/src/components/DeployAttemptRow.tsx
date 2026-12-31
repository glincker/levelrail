import { Link, useNavigate } from '@tanstack/react-router'
import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BanGlassIcon,
  ChevronRightGlassIcon,
  CopyGlassIcon,
  DatabaseGlassIcon,
  EllipsisGlassIcon,
  ExternalLinkGlassIcon,
  GitCompareGlassIcon,
  LockGlassIcon,
  RefreshCwGlassIcon,
  RotateCcwGlassIcon,
  ScrollGlassIcon,
  SquareCheckGlassIcon,
} from '@thesvg/ui-react'
import type { DeployAttempt } from '../types/deployAttempt'
import type { ReconcileCondition } from '../types/deploy'
import type { RollbackTarget } from '../types/deployGate'
import type { EnvironmentResource } from '../types/environment'
import { usePublishLockActions } from '../queries/publishLock'
import { useRollbackAttempt } from '../hooks/useRollbackAttempt'
import { computeDeployStages } from '../lib/deployStages'
import {
  DEPLOY_ATTEMPT_STATUS_ICON,
  DEPLOY_ATTEMPT_STATUS_TONE,
} from '../lib/deployAttemptPresentation'
import { deployTriggerKind } from '../lib/deployHistorySummary'
import { deployCopyOf } from '../lib/deployCopy'
import { formatDeployDuration } from '../lib/deployDuration'
import { copyText } from '../lib/clipboard'
import { deployPageURL } from '../lib/deployViewUrl'
import { CancelDeployDialog } from './CancelDeployDialog'
import { RollbackImpactPanel } from './RollbackImpactPanel'
import { RollbackOfferButton } from './RollbackOfferButton'
import { RollbackTargetBadge } from './RollbackTargetBadge'
import { RollbackWithDataDialog } from './RollbackWithDataDialog'
import { DeployAttemptFailure } from './DeployAttemptFailure'
import { DeployAttemptMeta } from './DeployAttemptMeta'
import { DeployAttemptNote } from './DeployAttemptNote'
import { DeployPinButton, DeployPinnedBadge } from './DeployPinButton'
import { StatusReasonTip } from './StatusReasonTip'
import { ActionMenu, RelativeTime } from './kit'
import { formatRelativeTime } from '../lib/relativeTime'
import { cn } from '@/lib/utils'
import { commitSubject } from '../lib/deploymentPresentation'
import { releaseLabel } from '../lib/releaseLabel'
import { unpinnedImage } from '../lib/imageDigest'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { CopyAsCommand } from './CopyAsCommand'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import { ClipReveal } from '@/components/ui/ClipReveal'

const TONE_TEXT: Record<string, string> = {
  success: 'text-tone-success',
  danger: 'text-tone-danger',
  warning: 'text-tone-warning',
  info: 'text-tone-info',
  neutral: 'text-muted-foreground',
}

// A poll-started deploy carries this code; the trigger chip already says so.
const POLLED_REASON = 'DetectedByPoll'

function shortTag(image: string): string {
  const tag = unpinnedImage(image).split(':').pop() ?? image
  return /^[0-9a-f]{40}$/.test(tag) ? tag.slice(0, 7) : tag
}

// A promote or rollback copies a finished build, so it has no duration of its own.
function rowDuration(attempt: DeployAttempt): string {
  if (deployCopyOf(attempt) || !attempt.finished_at) return ''
  const ms =
    new Date(attempt.finished_at).getTime() -
    new Date(attempt.started_at).getTime()
  return ms < 1000
    ? ''
    : formatDeployDuration(attempt.started_at, attempt.finished_at)
}

export function DeployAttemptRow({
  appName,
  attempt,
  isLatestAttempt,
  conditions,
  isSelected,
  onToggleSelected,
  protectedEnv,
  ackProtected,
  visitUrl,
  rollbackTarget,
  lastGood,
  comparing = false,
}: {
  appName: string
  visitUrl?: string
  rollbackTarget?: RollbackTarget
  /** Newest successful deploy, offered as the rollback target of a failed row. */
  lastGood?: DeployAttempt
  /** True while any row is selected, so every checkbox stays visible. */
  comparing?: boolean
  attempt: DeployAttempt
  isLatestAttempt: boolean
  conditions: ReconcileCondition[]
  isSelected: boolean
  onToggleSelected: () => void
  protectedEnv: EnvironmentResource | undefined
  ackProtected: boolean
}) {
  useTranslation('buildAdvice', { useSuspense: false })
  const { t } = useTranslation('common')
  const { t: tSafety } = useTranslation('deploySafety')
  const { t: tDetail } = useTranslation('deployDetail')
  const { t: tRow } = useTranslation('deploys')
  const navigate = useNavigate()
  const { rollback, blocked: rollbackBlocked } = useRollbackAttempt(
    appName,
    protectedEnv,
    ackProtected,
  )
  const { publish, rollbackAndLock } = usePublishLockActions(appName)
  const [cancelDialogOpen, setCancelDialogOpen] = useState(false)
  const [dataDialogOpen, setDataDialogOpen] = useState(false)
  // Kept after closing so the dialog does not change text while it animates out.
  const [rollbackTo, setRollbackTo] = useState(attempt)
  const [rollbackOpen, setRollbackOpen] = useState(false)
  const [rollbackLocks, setRollbackLocks] = useState(false)
  const [schemaBlocked, setSchemaBlocked] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const detailId = useId()
  const isCancelable =
    attempt.status === 'queued' ||
    attempt.status === 'running' ||
    attempt.status === 'held' ||
    attempt.status === 'awaiting_approval'
  // Stage vocabulary (Build/Roll out) reuses computeDeployStages, the
  // same derivation the live deploy view uses: only meaningful for the
  // latest attempt, since reconcile conditions carry no per-attempt
  // history (see that function's own doc comment).
  const stageLabel = isLatestAttempt
    ? computeDeployStages(attempt, conditions, true).find((s) =>
        attempt.status === 'failed'
          ? s.status === 'failed'
          : s.status === 'running',
      )?.label
    : undefined

  // The server marks exactly one deploy live; rollout_state stays 'serving' on
  // superseded rows, so it cannot decide this.
  const live = attempt.live === true
  const held = attempt.publish_state === 'held'
  const canRollBack = attempt.status === 'succeeded' && !live && !held
  const lockToastError = (error: Error) =>
    toast.add({
      title: t('publishLock.error', { ns: 'deploySafety' }),
      description: error.message,
      type: 'error',
    })
  const handlePublish = () =>
    publish.mutate(attempt.id, {
      onSuccess: () =>
        toast.add({
          title: t('publishLock.publishedToast', { ns: 'deploySafety' }),
          type: 'success',
        }),
      onError: lockToastError,
    })

  const title =
    (attempt.commit_message && commitSubject(attempt.commit_message)) ||
    shortTag(attempt.image)
  const ref = releaseLabel(attempt)
  const rollbackRef = releaseLabel(rollbackTo)
  const askRollback = (target: DeployAttempt, lock = false) => {
    setRollbackTo(target)
    setRollbackLocks(lock)
    setRollbackOpen(true)
  }
  const detail = {
    to: '/apps/$name/deploys/$deployId/logs' as const,
    params: { name: appName, deployId: attempt.id },
  }
  const compareLink = {
    to: '/apps/$name/deploys/compare' as const,
    params: { name: appName },
    search: { from: attempt.id },
  }
  const menuItems = [
    {
      id: 'logs',
      label: t('deployHistory.viewLogs'),
      icon: <ScrollGlassIcon className="size-5" />,
      onSelect: () => {
        void navigate(detail)
      },
    },
    {
      id: 'copy-link',
      label: tDetail('share.copy'),
      icon: <CopyGlassIcon className="size-5" />,
      onSelect: () => {
        void copyText(deployPageURL(appName, attempt.id), undefined, {
          title: t('logs.step.linkCopied'),
        })
      },
    },
    {
      id: 'select',
      label: t('deployHistory.selectToCompare'),
      icon: <SquareCheckGlassIcon className="size-5" />,
      onSelect: onToggleSelected,
    },
    {
      id: 'compare',
      label: tRow('attemptRow.compareCurrent'),
      description: tRow('attemptRow.compareCurrentHint'),
      icon: <GitCompareGlassIcon className="size-5" />,
      onSelect: () => {
        void navigate(compareLink)
      },
    },
    ...(canRollBack
      ? [
          {
            id: 'rollback',
            label: t('deployHistory.promote'),
            description: attempt.image_digest
              ? t('deployHistory.promoteHint')
              : tRow('attemptRow.noDigest'),
            icon: <RotateCcwGlassIcon className="size-5" />,
            disabled: rollbackBlocked,
            onSelect: () => {
              askRollback(attempt)
            },
          },
          {
            id: 'rollback-lock',
            label: t('publishLock.rollbackLock', { ns: 'deploySafety' }),
            description: t('publishLock.rollbackLockHint', {
              ns: 'deploySafety',
            }),
            icon: <LockGlassIcon className="size-5" />,
            disabled: rollbackBlocked || rollbackAndLock.isPending,
            onSelect: () => {
              askRollback(attempt, true)
            },
          },
        ]
      : []),
    ...(attempt.status === 'succeeded'
      ? [
          {
            id: 'rollback-with-data',
            label: t('rollbackWithData.menuLabel', { ns: 'deploys' }),
            description: t('rollbackWithData.menuHint', { ns: 'deploys' }),
            icon: <DatabaseGlassIcon className="size-5" />,
            onSelect: () => {
              setDataDialogOpen(true)
            },
          },
        ]
      : []),
    ...(isCancelable
      ? [
          {
            id: 'cancel',
            label: tRow('attemptRow.cancelDeploy'),
            description:
              attempt.status === 'running'
                ? tRow('attemptRow.cancelRunningHint')
                : tRow('attemptRow.cancelQueuedHint'),
            icon: <BanGlassIcon className="size-5" />,
            tone: 'danger' as const,
            onSelect: () => {
              setCancelDialogOpen(true)
            },
          },
        ]
      : []),
  ]

  const StatusIcon = DEPLOY_ATTEMPT_STATUS_ICON[attempt.status]
  const tone = DEPLOY_ATTEMPT_STATUS_TONE[attempt.status]
  const trigger = deployTriggerKind(attempt)
  const duration = rowDuration(attempt)
  const failed = attempt.status === 'failed'
  const cause = failed ? (attempt.failure?.cause ?? attempt.error) : undefined
  const reason =
    failed && attempt.reason && attempt.reason !== POLLED_REASON
      ? attempt.reason
      : undefined
  const visit = live ? visitUrl : attempt.deploy_url

  return (
    <li
      id={`deploy-${attempt.id}`}
      className={cn(
        'group border-b border-border last:border-b-0',
        isSelected && 'bg-muted/50',
      )}
    >
      <div className="relative flex min-h-11 items-center gap-2 px-3 py-1.5 transition-colors hover:bg-muted/40">
        <div
          className={cn(
            'relative z-10 flex size-5 shrink-0 items-center justify-center transition-opacity motion-reduce:transition-none focus-within:opacity-100 max-sm:hidden',
            !comparing &&
              !isSelected &&
              'opacity-0 group-hover:opacity-100 [@media(hover:none)]:opacity-100',
          )}
        >
          <Checkbox
            checked={isSelected}
            onCheckedChange={onToggleSelected}
            aria-label={tRow('attemptRow.select', { title })}
          />
        </div>
        <span
          className={cn(
            'flex shrink-0 items-center justify-center',
            TONE_TEXT[tone],
          )}
        >
          <SpinIcon
            icon={StatusIcon}
            className={cn('size-5', attempt.status === 'running' && 'lr-spin')}
            aria-label={tRow(`attemptRow.status.${attempt.status}`)}
          />
        </span>
        <Link
          {...detail}
          className={cn(
            'min-w-0 truncate text-sm font-medium text-foreground after:absolute after:inset-0 hover:underline',
            cause ? 'max-md:flex-1 md:max-w-[40%] md:shrink-0' : 'flex-1',
          )}
        >
          <ClipReveal text={attempt.commit_message || attempt.image} />
          {title}
        </Link>
        {cause ? (
          <span className="hidden min-w-0 flex-1 truncate text-xs font-medium text-tone-danger md:block">
            <ClipReveal text={cause} />
            {cause}
          </span>
        ) : null}
        {reason ? (
          <span className="hidden shrink-0 items-center gap-1 text-xs text-muted-foreground md:inline-flex">
            <span className="relative z-10 rounded border border-tone-danger-border px-1.5 py-px font-mono">
              {reason}
            </span>
            <StatusReasonTip code={reason} />
          </span>
        ) : null}
        <div className="flex shrink-0 items-center gap-1.5">
          {live ? (
            <Badge variant="success" className="shrink-0">
              {t('deployHistory.current')}
            </Badge>
          ) : (
            <RollbackTargetBadge target={rollbackTarget} />
          )}
          {attempt.pinned ? <DeployPinnedBadge /> : null}
          {attempt.outcome === 'failed' && !failed ? (
            <Badge
              variant="destructive"
              className="shrink-0"
              title={attempt.outcome_reason}
            >
              {t('deployHistory.outcomeFailed')}
            </Badge>
          ) : null}
          {attempt.status === 'running' && stageLabel ? (
            <Badge variant="muted" className="shrink-0 max-sm:hidden">
              {stageLabel}
            </Badge>
          ) : null}
          {ref !== title ? (
            <span className="hidden font-mono text-xs text-muted-foreground md:inline">
              {ref}
            </span>
          ) : null}
          <Badge variant="muted" className="hidden shrink-0 sm:inline-flex">
            {t(`deployHistory.trigger.${trigger}`)}
          </Badge>
          <span className="hidden w-14 text-right text-xs text-muted-foreground tabular-nums md:inline">
            {duration}
          </span>
          <span className="w-16 text-right text-xs whitespace-nowrap text-muted-foreground max-sm:hidden">
            <RelativeTime at={attempt.started_at} live />
          </span>
        </div>
        <div className="relative z-10 flex shrink-0 items-center gap-0.5">
          {held ? (
            <Button
              size="xs"
              disabled={publish.isPending}
              onClick={handlePublish}
            >
              {t('publishLock.publish', { ns: 'deploySafety' })}
            </Button>
          ) : null}
          <Button
            variant="ghost"
            size="xs"
            nativeButton={false}
            className="max-md:hidden"
            render={<Link {...detail} />}
          >
            <ScrollGlassIcon className="size-5" data-icon="inline-start" />
            {attempt.status === 'running'
              ? t('deployHistory.watchLog')
              : t('deployHistory.viewLogs')}
          </Button>
          <Button
            variant="ghost"
            size="xs"
            nativeButton={false}
            render={<Link to="/deployments" search={{ d: attempt.id }} />}
          >
            {t('deployHistory.note')}
          </Button>
          {live ? (
            <RollbackOfferButton
              appName={appName}
              forDeployId={attempt.id}
              variant="outline"
            />
          ) : null}
          {canRollBack ? (
            <Button
              variant="ghost"
              size="xs"
              className="max-md:hidden"
              disabled={rollbackBlocked}
              onClick={() => askRollback(attempt)}
            >
              <RotateCcwGlassIcon className="size-5" data-icon="inline-start" />
              {t('deployHistory.rollBack')}
            </Button>
          ) : null}
          <Button
            variant="ghost"
            size="icon-xs"
            nativeButton={false}
            className="max-md:hidden"
            aria-label={t('deployHistory.compareWith', { title })}
            title={t('deployHistory.compareWithCurrent')}
            render={<Link {...compareLink} />}
          >
            <GitCompareGlassIcon className="size-5" />
          </Button>
          {visit ? (
            <Button
              variant="ghost"
              size="icon-xs"
              nativeButton={false}
              className="max-md:hidden"
              aria-label={t('deployHistory.visitLabel', { url: visit })}
              render={
                <a href={visit} target="_blank" rel="noopener noreferrer" />
              }
            >
              <ExternalLinkGlassIcon className="size-5" />
            </Button>
          ) : null}
          {attempt.status === 'succeeded' && !isLatestAttempt ? (
            <CopyAsCommand
              subject={attempt.id}
              actions={[
                { kind: 'deploy.rollback', app: appName, deployId: attempt.id },
              ]}
            />
          ) : null}
          {attempt.status === 'succeeded' || attempt.pinned ? (
            <DeployPinButton appName={appName} attempt={attempt} />
          ) : null}
          <ActionMenu
            trigger={
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label={tRow('attemptRow.moreActions', { title })}
              >
                <EllipsisGlassIcon className="size-5" />
              </Button>
            }
            items={menuItems}
          />
          <Button
            variant="ghost"
            size="icon-xs"
            aria-expanded={expanded}
            aria-controls={detailId}
            aria-label={t(
              expanded ? 'deployHistory.collapse' : 'deployHistory.expand',
              { title },
            )}
            onClick={() => setExpanded((v) => !v)}
          >
            <ChevronRightGlassIcon
              aria-hidden="true"
              className={cn(
                'size-5 transition-transform motion-reduce:transition-none',
                expanded && 'rotate-90',
              )}
            />
          </Button>
        </div>
      </div>

      <div
        className={cn(
          'flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 px-3 pb-1.5 text-xs empty:hidden sm:pl-[3.25rem]',
          failed && !attempt.rerun_of && !attempt.retry && 'md:hidden',
        )}
      >
        {cause ? (
          <span className="min-w-0 truncate font-medium text-tone-danger md:hidden">
            <ClipReveal text={cause} />
            {cause}
          </span>
        ) : null}
        {reason ? (
          <span className="inline-flex items-center gap-1 text-muted-foreground md:hidden">
            <span className="rounded border border-tone-danger-border px-1.5 py-px font-mono">
              {reason}
            </span>
            <StatusReasonTip code={reason} />
          </span>
        ) : null}
        {failed ? null : <DeployAttemptNote attempt={attempt} />}
        {attempt.rerun_of ? (
          <Link
            to="/apps/$name/deploys/$deployId/logs"
            params={{ name: appName, deployId: attempt.rerun_of }}
            className="relative z-10 inline-flex shrink-0 items-center gap-1 text-muted-foreground hover:text-foreground hover:underline"
            aria-label={t('deployHistory.rerunOfLabel', {
              id: attempt.rerun_of,
            })}
          >
            <RefreshCwGlassIcon className="size-4.5" aria-hidden="true" />
            {t('deployHistory.rerunOf', {
              id: attempt.rerun_of.slice(0, 12),
            })}
          </Link>
        ) : null}
        {attempt.retry ? (
          <span className="inline-flex shrink-0 items-center gap-1.5 text-muted-foreground">
            {t('retry.line', {
              ns: 'deploys',
              attempt: attempt.retry.attempt,
              max: attempt.retry.max,
            })}
            {' ('}
            {t('retry.reason', {
              ns: 'deploys',
              reason: attempt.retry.code.replace(/_/g, ' '),
            })}
            {')'}
            {attempt.retry.next_at ? (
              <>
                {', '}
                {t('retry.in', {
                  ns: 'deploys',
                  when: formatRelativeTime(attempt.retry.next_at),
                })}
                {isCancelable ? (
                  <button
                    type="button"
                    className="relative z-10 underline hover:text-foreground"
                    onClick={() => setCancelDialogOpen(true)}
                  >
                    {t('retry.cancel', { ns: 'deploys' })}
                  </button>
                ) : null}
              </>
            ) : null}
          </span>
        ) : null}
      </div>

      <div
        id={detailId}
        hidden={!expanded}
        className="border-t border-border/60 bg-muted/20 px-3 py-2 sm:pl-[3.25rem]"
      >
        {expanded ? (
          <div className="space-y-2">
            <DeployAttemptMeta attempt={attempt} hideTime />
            {failed ? (
              <DeployAttemptFailure
                appName={appName}
                attempt={attempt}
                stageLabel={stageLabel}
                lastGood={lastGood}
                onRollbackLastGood={
                  lastGood ? () => askRollback(lastGood) : undefined
                }
                rollbackBlocked={rollbackBlocked}
              />
            ) : null}
          </div>
        ) : null}
      </div>

      {isCancelable ? (
        <CancelDeployDialog
          appName={appName}
          deployId={attempt.id}
          running={attempt.status === 'running'}
          open={cancelDialogOpen}
          onOpenChange={setCancelDialogOpen}
        />
      ) : null}
      {canRollBack || lastGood ? (
        <ConfirmDialog
          open={rollbackOpen}
          onOpenChange={setRollbackOpen}
          title={tSafety('rollbackConfirm.title', { ref: rollbackRef })}
          description={tSafety('rollbackConfirm.description')}
          consequences={[
            tSafety('rollbackConfirm.consequence', { ref: rollbackRef }),
            ...(rollbackLocks ? [tSafety('publishLock.rollbackLockHint')] : []),
          ]}
          confirmLabel={
            rollbackLocks
              ? tSafety('publishLock.rollbackLock')
              : tSafety('rollbackConfirm.confirm')
          }
          pendingLabel={tSafety('rollbackOffer.pending')}
          tone="destructive"
          pending={rollbackBlocked}
          confirmDisabled={schemaBlocked}
          onConfirm={() => {
            if (rollbackLocks) {
              rollbackAndLock.mutate(
                protectedEnv?.protected === true
                  ? { deployId: rollbackTo.id, confirm: ackProtected }
                  : rollbackTo.id,
                { onError: lockToastError },
              )
            } else {
              rollback(rollbackTo)
            }
            setRollbackOpen(false)
          }}
        >
          <RollbackImpactPanel
            onBlockedChange={setSchemaBlocked}
            appName={appName}
            targetDeployId={rollbackTo.id}
            enabled
          />
        </ConfirmDialog>
      ) : null}
      {attempt.status === 'succeeded' && dataDialogOpen ? (
        <RollbackWithDataDialog
          appName={appName}
          deployId={attempt.id}
          protectedEnv={protectedEnv?.protected === true}
          open={dataDialogOpen}
          onOpenChange={setDataDialogOpen}
        />
      ) : null}
    </li>
  )
}
