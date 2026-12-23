import { lazy, Suspense, useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { AppQrTile } from './AppQrTile'
import { NextStepBanner } from './NextStepBanner'
import { qrLockKey } from './qrLock'
import { QrPlaceholder } from '../security/QrPlaceholder'
import { useUrlReachability } from '../overview/useUrlReachability'
import { useAppUrl } from '../overview/useAppUrl'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import {
  deployIsHealthy,
  readNextStepDismissed,
  writeNextStepDismissed,
} from '../../lib/nextStepBanner'
import { useDiagnosisShown } from '../overview/useDiagnosisShown'
import type { AppDetail } from '../../types/appDetail'
import type { DeployAttempt } from '../../types/deployAttempt'

const AppQrPanel = lazy(() =>
  import('./AppQrPanel').then((m) => ({ default: m.AppQrPanel })),
)

const storageKey = (app: string) => `launch-success-dismissed:${app}`

function readDismissed(app: string): boolean {
  try {
    return localStorage.getItem(storageKey(app)) === '1'
  } catch {
    return false
  }
}

// The overview's single banner: the launch card right after the first
// successful deploy, otherwise one next step suggestion.
export function LaunchSuccessCard({
  app,
  attempts,
}: {
  app: AppDetail
  attempts: DeployAttempt[]
}) {
  const { t } = useTranslation('appSetup')
  const { t: tStatus } = useTranslation('appOverview')
  const url = useAppUrl(app)
  const popup = useRef<HTMLDivElement>(null)
  const [dismissed, setDismissed] = useState(() => readDismissed(app.name))
  const { copied, copy } = useCopyToClipboard()
  const succeeded = attempts.filter((a) => a.status === 'succeeded').length
  const { reach, shareUrl } = useUrlReachability(app, url)
  const diagnosisShown = useDiagnosisShown(app.name)
  // A stopped app is neither live nor waiting on a next step.
  if (app.suspended) return null
  // Only a ready app earns the success banner; a down or pending one stays quiet.
  if (
    dismissed ||
    diagnosisShown ||
    succeeded !== 1 ||
    !deployIsHealthy(attempts[0]) ||
    !url ||
    (reach.state !== 'reachable' && reach.state !== 'local_only')
  ) {
    // The banner's first title says the app is live, so a down app gets none.
    const latest = reach.state === 'down' ? undefined : attempts[0]
    return <NextStepBanner app={app} latest={latest} />
  }
  return (
    <section
      aria-label={t('launch.title')}
      className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-xl border border-border bg-card px-4 py-3"
    >
      <Popover>
        <PopoverTrigger
          render={
            <button
              type="button"
              aria-label={tStatus('status.qr.open')}
              className="shrink-0 rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
            />
          }
        >
          {shareUrl ? (
            <AppQrTile value={shareUrl} size={96} />
          ) : (
            <QrPlaceholder className="size-24" />
          )}
        </PopoverTrigger>
        <PopoverContent
          ref={popup}
          initialFocus={popup}
          align="start"
          className="w-80"
        >
          <Suspense fallback={<div className="h-72" aria-busy="true" />}>
            <AppQrPanel
              appName={app.name}
              url={url}
              shareUrl={shareUrl}
              reach={reach}
            />
          </Suspense>
        </PopoverContent>
      </Popover>
      <div className="min-w-0 flex-1 basis-40 space-y-0.5">
        <p className="text-sm font-medium">{t('launch.title')}</p>
        <a
          href={url}
          target="_blank"
          rel="noreferrer"
          className="block truncate text-sm underline"
        >
          {url}
        </a>
        <p className="text-xs text-muted-foreground">
          {shareUrl
            ? reach.state === 'reachable'
              ? t('launch.body')
              : tStatus('status.qr.fallback')
            : tStatus(`status.qr.locked.${qrLockKey(reach)}`)}
        </p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => copy(url)}
        >
          {copied ? (
            <CheckGlassIcon className="size-4" aria-hidden="true" />
          ) : (
            <CopyGlassIcon className="size-4" aria-hidden="true" />
          )}
          {copied ? t('launch.copied') : t('launch.copy')}
        </Button>
        {(app.domains?.length ?? 0) > 0 ? null : (
          <Button
            size="sm"
            render={
              <Link to="/apps/$name/domains" params={{ name: app.name }} />
            }
          >
            {t('nextStep.app_domain.cta')}
          </Button>
        )}
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t('launch.dismiss')}
          onClick={() => {
            setDismissed(true)
            // One dismiss covers the domain suggestion this card already made.
            writeNextStepDismissed(
              app.name,
              new Set(readNextStepDismissed(app.name)).add('app_domain'),
            )
            try {
              localStorage.setItem(storageKey(app.name), '1')
            } catch {
              // Dismissal only lasts this visit when storage is blocked.
            }
          }}
        >
          <XGlassIcon className="size-4.5" aria-hidden="true" />
        </Button>
      </div>
    </section>
  )
}
