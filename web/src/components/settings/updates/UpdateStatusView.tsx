import '../../../styles/upgradeMotion.css'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  ArrowUpGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ClockGlassIcon,
  ExternalLinkGlassIcon,
  InfoGlassIcon,
  LoaderCircleGlassIcon,
  RotateCcwGlassIcon,
  RotateCwGlassIcon,
} from '@thesvg/ui-react'
import { StatusPill } from '@/components/kit'
import { TONE, type Tone } from '@/components/kit/tone'
import { Card, CardContent } from '@/components/ui/card'
import { Button, buttonVariants } from '@/components/ui/button'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import { cn } from '@/lib/utils'
import type { SelfUpgradeInstall } from '@/queries/selfUpgrade'
import { isRunPhase, type UpgradePhase } from './updateState'

const PHASE_TONE: Record<UpgradePhase, Tone> = {
  idle: 'neutral',
  upToDate: 'success',
  available: 'info',
  scheduled: 'info',
  checking: 'info',
  downloading: 'info',
  backingUp: 'info',
  restarting: 'info',
  verifying: 'info',
  done: 'success',
  failed: 'danger',
  rolledBack: 'warning',
  checkFailed: 'danger',
  noReleases: 'neutral',
  hostBinary: 'neutral',
}

const GLOW: Record<Tone, string> = {
  success: 'from-tone-success-soft',
  info: 'from-tone-info-soft',
  warning: 'from-tone-warning-soft',
  danger: 'from-tone-danger-soft',
  neutral: 'from-muted/60',
  accent: 'from-muted/60',
}

function PhaseIcon({ phase }: { phase: UpgradePhase }) {
  const props = { size: '1.4em', className: 'size-6' }
  if (isRunPhase(phase) || phase === 'checking') {
    return (
      <SpinIcon
        icon={LoaderCircleGlassIcon}
        size="1.4em"
        className="lr-spin size-6 motion-reduce:animate-none"
      />
    )
  }
  switch (phase) {
    case 'upToDate':
    case 'done':
      return <CircleCheckGlassIcon {...props} />
    case 'available':
      return <ArrowUpGlassIcon {...props} />
    case 'scheduled':
      return <ClockGlassIcon {...props} />
    case 'rolledBack':
      return <RotateCcwGlassIcon {...props} />
    case 'failed':
    case 'checkFailed':
      return <CircleAlertGlassIcon {...props} />
    default:
      return <InfoGlassIcon {...props} />
  }
}

function InstallChip({ install }: { install: SelfUpgradeInstall }) {
  const { t } = useTranslation('updates')
  const brand: BrandIconName | null =
    install.host ??
    (install.manager === 'unraid'
      ? 'unraid'
      : install.kind === 'container'
        ? 'docker'
        : null)
  const parts = [
    t(`hero.install.${install.kind}`),
    install.manager ? t(`hero.manager.${install.manager}`) : '',
    install.host ? t(`hero.host.${install.host}`) : '',
  ].filter(Boolean)
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border border-border bg-background/60 px-2 py-0.5">
      {brand ? <BrandIcon name={brand} mono className="size-3.5" /> : null}
      <span className="sr-only">{t('hero.runsAs')}</span>
      {parts.join(' · ')}
    </span>
  )
}

function VersionTile({
  label,
  version,
  accent = false,
}: {
  label: string
  version: string
  accent?: boolean
}) {
  return (
    <div
      className={cn(
        'min-w-0 rounded-lg border px-3 py-2 backdrop-blur-sm',
        accent
          ? 'border-primary/40 bg-primary/5'
          : 'border-border bg-background/60',
      )}
    >
      <div className="text-xs text-muted-foreground">{label}</div>
      <code className="block font-mono text-base font-semibold break-all">
        {version}
      </code>
    </div>
  )
}

export interface UpdateStatusViewProps {
  phase: UpgradePhase
  currentVersion: string
  latestVersion: string | null
  /** Version of the running or just finished attempt, when there is one. */
  targetVersion?: string
  edge: boolean
  lastChecked: string | null
  lastBackup?: string | null
  install?: SelfUpgradeInstall
  checking: boolean
  errorMessage?: string
  releaseUrl: string | null
  onCheck: () => void
  hideActions?: boolean
  /** The single primary action, placed beside the status. */
  actions?: ReactNode
  children?: ReactNode
}

// Presentational hero: the phase is derived by the caller so every state can
// be rendered and tested without any query.
export function UpdateStatusView({
  phase,
  currentVersion,
  latestVersion,
  targetVersion,
  edge,
  lastChecked,
  lastBackup,
  install,
  checking,
  errorMessage,
  releaseUrl,
  onCheck,
  hideActions = false,
  actions,
  children,
}: UpdateStatusViewProps) {
  const { t } = useTranslation('updates')
  const toneName = PHASE_TONE[phase]
  const tone = TONE[toneName]
  const running = isRunPhase(phase)
  const target = targetVersion || latestVersion || ''
  const showTarget =
    target !== '' &&
    target !== currentVersion &&
    (running || phase === 'available' || phase === 'scheduled')

  let headline: string
  switch (phase) {
    case 'upToDate':
      headline = edge ? t('version.upToDateEdge') : t('version.upToDate')
      break
    case 'available':
      headline = t(edge ? 'version.latestEdge' : 'version.latest', {
        version: latestVersion ?? '',
      })
      break
    case 'scheduled':
      headline = t('status.state.scheduled')
      break
    case 'checkFailed':
      headline = t('status.checkFailedTitle')
      break
    case 'hostBinary':
      headline = t('version.edgeHostBinary')
      break
    case 'noReleases':
      headline = t('version.none')
      break
    case 'done':
      headline = t('progress.end.succeeded', { version: target })
      break
    case 'failed':
      headline = t('progress.end.failed', { version: target })
      break
    case 'rolledBack':
      headline = t('progress.end.rolled_back', { version: target })
      break
    default:
      headline = running
        ? t('progress.running', { version: target })
        : t('status.checking')
  }

  return (
    <Card className="relative isolate overflow-hidden bg-card/85 backdrop-blur-md">
      <div
        aria-hidden
        className={cn(
          'pointer-events-none absolute inset-x-0 top-0 -z-10 h-32 bg-gradient-to-b to-transparent',
          GLOW[toneName],
        )}
      />
      <CardContent className="space-y-4">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div className="flex min-w-0 flex-1 items-start gap-3">
            <span
              data-testid="update-state-icon"
              className={cn(
                'relative flex size-11 shrink-0 items-center justify-center rounded-xl border',
                tone.soft,
                tone.text,
                tone.border,
              )}
            >
              <PhaseIcon phase={phase} />
            </span>
            <div className="min-w-0 space-y-1" aria-live="polite">
              <StatusPill
                tone={toneName}
                size="sm"
                label={t(`status.state.${phase}`)}
              />
              <h2
                key={headline}
                className="upg-fade text-lg font-semibold text-balance"
              >
                {headline}
              </h2>
              {phase === 'checkFailed' ? (
                <p
                  role="alert"
                  className="max-w-prose text-sm text-destructive"
                >
                  {t('status.checkFailedBody', {
                    message: errorMessage ?? '',
                  })}
                </p>
              ) : null}
            </div>
          </div>
          {actions}
          {hideActions ? null : (
            <div className="flex flex-col gap-2 sm:shrink-0 sm:flex-row sm:items-center">
              <Button
                type="button"
                variant="ghost"
                disabled={checking}
                className="w-full sm:w-auto"
                onClick={onCheck}
              >
                <RotateCwGlassIcon
                  size="1.4em"
                  className={checking ? 'motion-safe:animate-spin' : ''}
                />
                {checking ? t('status.checking') : t('status.checkNow')}
              </Button>
              {!edge && phase === 'available' && releaseUrl ? (
                <a
                  href={releaseUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className={cn(
                    buttonVariants({ variant: 'outline' }),
                    'w-full sm:w-auto',
                  )}
                >
                  {t('status.viewNotes')}
                  <ExternalLinkGlassIcon size="1.4em" />
                </a>
              ) : null}
            </div>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <VersionTile
            label={t('status.runningVersion')}
            version={currentVersion}
          />
          {showTarget ? (
            <>
              <ArrowRightGlassIcon
                aria-hidden
                className={cn(
                  'size-5 shrink-0 text-muted-foreground',
                  running && 'motion-safe:animate-pulse',
                )}
              />
              <VersionTile label={t('hero.target')} version={target} accent />
            </>
          ) : null}
          <div className="flex w-full flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground sm:ml-auto sm:w-auto">
            {install ? <InstallChip install={install} /> : null}
            {lastBackup ? (
              <span>{t('hero.lastBackup', { time: lastBackup })}</span>
            ) : null}
            <span>
              {lastChecked
                ? t('status.lastChecked', { time: lastChecked })
                : t('status.neverChecked')}
            </span>
          </div>
        </div>
        {children}
      </CardContent>
    </Card>
  )
}
