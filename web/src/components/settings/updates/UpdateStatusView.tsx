import '../../../styles/upgradeMotion.css'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon } from '@thesvg/ui-react'
import { StatusPill } from '@/components/kit'
import type { Tone } from '@/components/kit/tone'
import { Card, CardContent } from '@/components/ui/card'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import type { SelfUpgradeInstall } from '@/queries/selfUpgrade'
import { isRunPhase, type UpgradePhase } from './updateState'
import { shortVersion } from './versionHistory'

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

function InstallType({ install }: { install: SelfUpgradeInstall }) {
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
    <span className="inline-flex items-center gap-1.5">
      {brand ? <BrandIcon name={brand} mono className="size-3.5" /> : null}
      <span className="sr-only">{t('hero.runsAs')}</span>
      {parts.join(' · ')}
    </span>
  )
}

export interface UpdateStatusViewProps {
  phase: UpgradePhase
  brandName: string
  latestVersion: string | null
  /** Version of the running or just finished attempt, when there is one. */
  targetVersion?: string
  edge: boolean
  /** The database is newer than every published release. */
  ahead?: boolean
  /** The running version is not a release tag. */
  devBuild?: boolean
  lastChecked: string | null
  lastBackup?: string | null
  install?: SelfUpgradeInstall
  errorMessage?: string
  /** One line: when it installs, or what stops it. */
  summary?: ReactNode
  actions?: ReactNode
  /** Opens the list of blockers, beside the state. */
  chip?: ReactNode
  /** Small link in the meta line. */
  notesLink?: ReactNode
  /** Right column, the version timeline. */
  visual?: ReactNode
  children?: ReactNode
}

// Presentational hero: the phase is derived by the caller so every state can
// be rendered and tested without any query.
export function UpdateStatusView({
  phase,
  brandName,
  latestVersion,
  targetVersion,
  edge,
  ahead = false,
  devBuild = false,
  lastChecked,
  lastBackup,
  install,
  errorMessage,
  summary,
  actions,
  chip,
  notesLink,
  visual,
  children,
}: UpdateStatusViewProps) {
  const { t } = useTranslation('updates')
  const running = isRunPhase(phase)
  const target = shortVersion(targetVersion || latestVersion || '')

  let headline: string
  switch (phase) {
    case 'upToDate':
      headline = !ahead
        ? t('hero.upToDate', { brand: brandName })
        : devBuild
          ? t('upgradeNow.hero.aheadTitle')
          : t('upgradeNow.hero.aheadReleaseTitle')
      break
    case 'available':
    case 'scheduled':
      headline = edge
        ? t('version.latestEdge', { version: target })
        : t('hero.ready', { brand: brandName, version: target })
      break
    case 'checkFailed':
      headline = t('status.checkFailedTitle')
      break
    case 'hostBinary':
      headline = t('edge.binaryTitle')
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
    <Card className="bg-card/85 backdrop-blur-md">
      <CardContent className="space-y-4">
        <div className="grid items-center gap-x-8 gap-y-5 md:grid-cols-[minmax(0,1fr)_17rem]">
          <div className="min-w-0 space-y-3">
            <div className="space-y-1.5" aria-live="polite">
              <div className="flex flex-wrap items-center gap-2">
                <StatusPill
                  tone={PHASE_TONE[phase]}
                  size="sm"
                  live={running}
                  label={t(`status.state.${phase}`)}
                  icon={
                    phase === 'checking' ? (
                      <RotateCwGlassIcon
                        aria-hidden="true"
                        className="size-3 motion-safe:animate-spin"
                      />
                    ) : undefined
                  }
                />
                {chip}
              </div>
              <h2
                key={headline}
                className="upg-fade text-xl font-semibold text-balance break-words"
              >
                {headline}
              </h2>
              {phase === 'checkFailed' ? (
                <p
                  role="alert"
                  className="max-w-prose break-words text-destructive"
                >
                  {t('status.checkFailedBody', {
                    message: errorMessage ?? '',
                  })}
                </p>
              ) : summary ? (
                <p className="max-w-prose text-sm text-muted-foreground">
                  {summary}
                </p>
              ) : null}
            </div>
            {actions}
          </div>
          {visual}
        </div>
        {children}
        <p className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
          {install ? <InstallType install={install} /> : null}
          {lastBackup ? (
            <span>{t('hero.lastBackup', { time: lastBackup })}</span>
          ) : null}
          <span>
            {lastChecked
              ? t('status.lastChecked', { time: lastChecked })
              : t('status.neverChecked')}
          </span>
          {notesLink}
        </p>
      </CardContent>
    </Card>
  )
}
