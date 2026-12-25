import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  leftApps,
  runSharedEnvApply,
  type AppApply,
  type AppApplyState,
  type ApplyOffer,
} from '../../lib/sharedEnvApply'

const STATE_TONE: Record<AppApplyState, string> = {
  waiting: 'text-muted-foreground',
  restarting: 'text-foreground',
  healthy: 'text-tone-success',
  skipped_stopped: 'text-muted-foreground',
  skipped_protected: 'text-tone-warning',
  refused: 'text-tone-warning',
  failed: 'text-destructive',
  not_restarted: 'text-tone-warning',
}

// Offers to restart the apps a saved shared variable left on the old value.
export function SharedEnvApplyPanel({
  offer,
  blocked = false,
  superseded = false,
  onStart,
  onFinished,
}: {
  offer: ApplyOffer
  /** Another run is still going, so this one cannot start yet. */
  blocked?: boolean
  /** A newer offer took over the apps left here. */
  superseded?: boolean
  onStart?: () => void
  /** Gets the apps still on the old value once a run ends. */
  onFinished: (left: string[]) => void
}) {
  const { t } = useTranslation('environments')
  const [results, setResults] = useState<AppApply[]>([])
  const [running, setRunning] = useState(false)

  // Leaving the page or saving again must not start more restarts.
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  useEffect(() => {
    if (!running) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
    }
  }, [running])

  async function run(apps: string[]) {
    onStart?.()
    setRunning(true)
    const done = await runSharedEnvApply(apps, setResults, () => gone.current)
    if (gone.current) return
    setRunning(false)
    onFinished(leftApps(done))
  }

  if (offer.apps.length === 0 && offer.hidden === 0) return null
  const left = leftApps(results)
  const started = results.length > 0

  return (
    <div className="space-y-2 rounded-md border p-3 text-sm" role="status">
      {!started && offer.apps.length > 0 ? (
        <p>
          {t('sharedApply.pending', {
            count: offer.apps.length,
            apps: offer.apps.join(', '),
          })}
        </p>
      ) : null}
      {offer.hidden > 0 ? (
        <p className="text-tone-warning">
          {t('sharedApply.hidden', { count: offer.hidden })}
        </p>
      ) : null}
      {offer.buildKeys.length > 0 ? (
        <p className="text-tone-warning">
          {t('sharedApply.buildTime', { keys: offer.buildKeys.join(', ') })}
        </p>
      ) : null}
      {started ? (
        <ul className="space-y-1">
          {results.map((r) => (
            <li key={r.app} className="flex flex-wrap items-baseline gap-2">
              <span className="font-mono break-all">{r.app}</span>
              <span className={STATE_TONE[r.state]}>
                {t(`sharedApply.state.${r.state}`)}
              </span>
              {r.reason || r.detail ? (
                <span className="text-xs break-words text-muted-foreground">
                  {r.reason
                    ? t(`sharedApply.reason.${r.reason}`, { detail: r.detail })
                    : r.detail}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {running ? (
        <p className="text-muted-foreground">{t('sharedApply.keepOpen')}</p>
      ) : null}
      {!running && !started && offer.apps.length > 0 ? (
        <>
          <p className="text-muted-foreground">
            {t('sharedApply.alsoPending')}
          </p>
          {blocked ? (
            <p className="text-tone-warning">{t('sharedApply.blocked')}</p>
          ) : null}
          <Button
            size="sm"
            disabled={blocked}
            onClick={() => void run(offer.apps)}
          >
            {t('sharedApply.restart')}
          </Button>
        </>
      ) : null}
      {!running && !superseded && left.length > 0 ? (
        <Button size="sm" variant="outline" onClick={() => void run(left)}>
          {t('sharedApply.retry')}
        </Button>
      ) : null}
    </div>
  )
}

// ref: 1969918355b0
