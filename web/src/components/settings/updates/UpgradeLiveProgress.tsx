import '../../../styles/upgradeMotion.css'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import {
  downloadPercent,
  formatBytes,
  type ActionState,
} from '@/lib/upgradeControl'
import { formatElapsed } from '@/lib/upgradeTime'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { scaleClass } from './progressScale'
import { UpgradeStepper } from './UpgradeStepper'
import type { UpgradeStage } from './updateState'

export interface UpgradeLiveProgressProps {
  stage: UpgradeStage
  step: string
  /** Overall progress of the attempt, null before the first step reports. */
  percent: number | null
  startedAtMs: number
  lastProgressMs: number
  now: number
  downloadedBytes?: number
  totalBytes?: number
  stalled: boolean
  /** A restart or silence longer than the server expects. */
  slow: boolean
  reconnecting: boolean
  actions: ActionState
  busy: boolean
  /** The server's own explanation of a stall. */
  message?: string
  onCancel: () => void
  onRetry: () => void
  onRestart: () => void
  onRetryNow: () => void
}

// Stepper, one progress bar and the current step. Restarting is a normal,
// calm phase; only an overrun or a stall raises a warning.
export function UpgradeLiveProgress({
  stage,
  step,
  percent,
  startedAtMs,
  lastProgressMs,
  now,
  downloadedBytes,
  totalBytes,
  stalled,
  slow,
  reconnecting,
  actions,
  busy,
  message,
  onCancel,
  onRetry,
  onRestart,
  onRetryNow,
}: UpgradeLiveProgressProps) {
  const { t } = useTranslation('updates')
  const download = downloadPercent(downloadedBytes, totalBytes)
  const stepName = step
    ? t(`selfUpgrade.step.${step}`, { defaultValue: step })
    : t('control.starting')
  const calm = !slow && !stalled && (reconnecting || stage === 'restart')
  const moving = !slow && !stalled
  return (
    <section aria-label={t('control.liveLabel')} className="space-y-3">
      <UpgradeStepper stage={stage} />

      <div className="space-y-1.5">
        <div
          role="progressbar"
          aria-label={t('control.progressLabel', { step: stepName })}
          aria-valuemin={0}
          aria-valuemax={100}
          aria-valuenow={percent ?? undefined}
          className="relative h-1.5 overflow-hidden rounded-full bg-muted"
        >
          <div
            className={cn(
              'h-full w-full origin-left rounded-full transition-transform duration-700 motion-reduce:transition-none',
              moving ? 'bg-primary' : 'bg-tone-warning-solid',
              scaleClass(percent ?? 5),
            )}
          />
          {moving ? (
            <div className="upg-sheen absolute inset-y-0 left-0 w-1/6 bg-gradient-to-r from-transparent via-background/70 to-transparent" />
          ) : null}
        </div>
        <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <span className="flex min-w-0 items-center gap-2">
            <TruncatedText
              as="span"
              text={stepName}
              className="truncate text-sm font-medium text-foreground"
            />
            {stage === 'download' && download !== null && totalBytes ? (
              <span className="tabular-nums">
                {t('control.bytes', {
                  done: formatBytes(downloadedBytes ?? 0),
                  total: formatBytes(totalBytes),
                  percent: download,
                })}
              </span>
            ) : null}
          </span>
          <span className="font-mono tabular-nums">
            {t('control.elapsed', { time: formatElapsed(now - startedAtMs) })}
          </span>
        </div>
      </div>

      {calm ? (
        <p
          role="status"
          className="flex items-center gap-2 rounded-xl border border-tone-info-border bg-tone-info-soft px-3 py-2 text-sm"
        >
          <span
            aria-hidden
            className="upg-breathe size-2 shrink-0 rounded-full bg-tone-info-solid"
          />
          {t('control.restarting')}
        </p>
      ) : null}
      {reconnecting && !calm && !slow ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('control.reconnecting')}
        </p>
      ) : null}

      {slow ? (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-2 rounded-xl border border-tone-warning-border bg-tone-warning-soft px-3 py-2 text-sm"
        >
          <TriangleAlertGlassIcon
            size="1.4em"
            aria-hidden="true"
            className="text-tone-warning"
          />
          <span className="min-w-0 flex-1">{t('control.slow')}</span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={onRetryNow}
          >
            {t('control.retryNow')}
          </Button>
          {reconnecting ? null : (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={onRestart}
            >
              {t('control.restartServer')}
            </Button>
          )}
        </div>
      ) : null}

      {stalled ? (
        <div
          role="alert"
          className="space-y-3 rounded-xl border border-tone-warning-border bg-tone-warning-soft p-3 text-sm"
        >
          <p className="flex items-center gap-2 font-medium text-tone-warning">
            <TriangleAlertGlassIcon size="1.4em" aria-hidden="true" />
            {t('control.stuckTitle', { step: stepName })}
          </p>
          <p className="text-muted-foreground">
            {t('control.stuckBody', {
              time: formatElapsed(now - lastProgressMs),
            })}
          </p>
          {message ? <p className="break-words">{message}</p> : null}
          <ul className="space-y-1 text-xs text-muted-foreground">
            {actions.showCancel ? <li>{t('control.cancelHint')}</li> : null}
            {actions.showRetry ? <li>{t('control.retryHint')}</li> : null}
            <li>{t('control.restartHint')}</li>
          </ul>
          <div className="flex flex-wrap gap-2">
            {actions.showRetry ? (
              <Button type="button" size="sm" disabled={busy} onClick={onRetry}>
                {t('control.retry')}
              </Button>
            ) : null}
            {actions.showCancel ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy || actions.cancelling}
                onClick={onCancel}
              >
                {actions.cancelling
                  ? t('control.cancelling')
                  : t('control.cancel')}
              </Button>
            ) : null}
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={onRestart}
            >
              {t('control.restartServer')}
            </Button>
          </div>
        </div>
      ) : null}
    </section>
  )
}
