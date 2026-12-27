import { Link } from '@tanstack/react-router'
import { CronPreview } from './CronPreview'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { useCanDeploy } from '../hooks/useCanDeploy'
import {
  useBaseImageAutoRebuild,
  useSetBaseImageAutoRebuild,
  type SetBaseImageAutoRebuild,
} from '../queries/baseImage'
import { SkeletonLine } from './kit'

// Used when the app has no window yet; deployments can tune it at build time.
const DEFAULT_WINDOW_MINUTES =
  Number(import.meta.env.VITE_IMAGE_UPDATE_WINDOW_MINUTES) || 120

const WINDOWS = [
  { cron: '', label: 'auto.window.any' },
  { cron: '0 3 * * *', label: 'auto.window.nightly' },
  { cron: '0 3 * * 6,0', label: 'auto.window.weekends' },
] as const

const BLOCKED = {
  no_update: 'auto.blocked.noFix',
  not_security_fix: 'auto.blocked.noFix',
  checks_off: 'auto.blocked.checksOff',
  scan_off: 'auto.blocked.scanOff',
  limit_off: 'auto.blocked.limitOff',
  hourly_limit: 'auto.blocked.hourlyLimit',
  stopped: 'auto.blocked.stopped',
  app_protected: 'auto.blocked.protected',
  protected: 'auto.blocked.protected',
  publish_locked: 'auto.blocked.publishLocked',
  already_rolled_back: 'auto.blocked.rolledBack',
  no_rollback_target: 'auto.blocked.noRollback',
  outside_window: 'auto.blocked.window',
  frozen: 'auto.blocked.frozen',
  node_full: 'auto.blocked.nodeFull',
  unhealthy: 'auto.blocked.unhealthy',
  no_git_source: 'reason.noGitSource',
  unsupported_source: 'reason.unsupportedSource',
  no_commit: 'reason.noCommit',
  deploy_pending: 'reason.deployPending',
  no_builder: 'reason.noBuilder',
} as const

const RUNS = {
  running: 'auto.run.running',
  applied: 'auto.run.applied',
  rolled_back: 'auto.run.rolledBack',
  failed: 'auto.run.failed',
  superseded: 'auto.run.superseded',
  inconclusive: 'auto.run.inconclusive',
} as const

const FAILURES = {
  build_failed: 'auto.failure.buildFailed',
  not_queued: 'auto.failure.notQueued',
  rollback_unavailable: 'auto.failure.rollbackUnavailable',
} as const

// BaseImageAutoRebuild opts one app into rebuilding on its own when a base
// image gets a security fix, and shows what that waits for.
export function BaseImageAutoRebuild({ appName }: { appName: string }) {
  const { t } = useTranslation('baseImage')
  const canDeploy = useCanDeploy()
  const auto = useBaseImageAutoRebuild(appName)
  const save = useSetBaseImageAutoRebuild(appName)
  const data = auto.data

  if (auto.isPending) return <SkeletonLine width="12rem" className="h-5" />
  if (auto.isError) {
    return (
      <div className="flex flex-wrap items-center gap-2 border-t border-border pt-3">
        <p role="alert" className="text-muted-foreground">
          {t('auto.loadFailed')}
        </p>
        <Button
          size="sm"
          variant="outline"
          disabled={auto.isFetching}
          onClick={() => void auto.refetch()}
        >
          {t('auto.retry')}
        </Button>
      </div>
    )
  }
  if (typeof data?.enabled !== 'boolean') return null

  const submit = (change: SetBaseImageAutoRebuild) =>
    save.mutate(change, {
      onSuccess: () => toast.add({ title: t('auto.saved'), type: 'success' }),
      onError: (error) =>
        toast.add({
          title: t('failed'),
          description: error.message,
          type: 'error',
        }),
    })

  const cron = data.window_cron ?? ''
  const blocked = data.blocked
    ? BLOCKED[data.blocked as keyof typeof BLOCKED]
    : undefined
  const run = data.last_run
  const runLabel = run ? RUNS[run.status as keyof typeof RUNS] : undefined
  const failure = run?.reason
    ? FAILURES[run.reason as keyof typeof FAILURES]
    : undefined
  const disabled = save.isPending || !canDeploy
  // A code with no translation still gets the server's own sentence.
  const cooling = data.blocked === 'cooldown' && data.next_allowed_at
  const unmapped = blocked || cooling ? undefined : data.blocked_message

  return (
    <div className="space-y-2 border-t border-border pt-3">
      <div className="flex items-center justify-between gap-4">
        <div className="min-w-0">
          <p className="font-medium">{t('auto.title')}</p>
          <p className="text-xs text-muted-foreground">
            {t('auto.description', { minutes: data.health_minutes })}
          </p>
        </div>
        <Switch
          checked={data.enabled}
          disabled={disabled}
          onCheckedChange={(enabled) => submit({ enabled })}
          aria-label={t('auto.title')}
        />
      </div>
      {canDeploy ? null : (
        <p className="text-xs text-muted-foreground">
          {t('auto.noPermission')}
        </p>
      )}
      {data.enabled ? (
        <>
          <label className="flex flex-wrap items-center gap-2">
            <span>{t('auto.window.label')}</span>
            <NativeSelect
              value={cron}
              disabled={disabled}
              onChange={(e) =>
                submit({
                  window_cron: e.target.value,
                  window_minutes: e.target.value
                    ? data.window_minutes || DEFAULT_WINDOW_MINUTES
                    : 0,
                })
              }
            >
              {WINDOWS.map((w) => (
                <option key={w.cron} value={w.cron}>
                  {t(w.label)}
                </option>
              ))}
              {WINDOWS.some((w) => w.cron === cron) ? null : (
                <option value={cron}>{cron}</option>
              )}
            </NativeSelect>
          </label>
          {cron ? <CronPreview cron={cron} timezone="UTC" /> : null}
          <p className="text-xs text-muted-foreground">
            {t('auto.window.shared')}
          </p>
          {data.blocked === 'cooldown' && data.next_allowed_at ? (
            <p className="text-muted-foreground">
              {t('auto.blocked.cooldown', {
                time: formatDateTime(data.next_allowed_at),
                interpolation: { escapeValue: false },
              })}
            </p>
          ) : null}
          {blocked ? (
            <p className="text-muted-foreground">{t(blocked)}</p>
          ) : null}
          {unmapped ? (
            <p className="text-muted-foreground">{unmapped}</p>
          ) : null}
        </>
      ) : null}
      {run && runLabel ? (
        <p
          role="status"
          className={
            run.status === 'failed' || run.status === 'rolled_back'
              ? 'text-tone-warning'
              : 'text-muted-foreground'
          }
        >
          {t(runLabel, {
            time: formatDateTime(run.started_at),
            interpolation: { escapeValue: false },
          })}
          {failure ? ` ${t(failure)}` : null}
          {!failure && run.message ? ` ${run.message}` : null}
        </p>
      ) : null}
      {run?.rollback_deploy_id ? (
        <Link
          to="/apps/$name/deploys/$deployId/logs"
          params={{ name: appName, deployId: run.rollback_deploy_id }}
          className="inline-block underline underline-offset-4"
        >
          {t('auto.rollbackDeploy')}
        </Link>
      ) : null}
    </div>
  )
}

// ref: 30d47fd2eaac
