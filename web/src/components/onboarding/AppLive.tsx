import { useEffect, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { appListQueryOptions } from '../../queries/apps'
import { useAppNetwork } from '../../queries/appNetwork'
import { useAppUrls } from '../../queries/appUrls'
import {
  APP_POLL_INTERVAL_MS,
  APP_SLOW_AFTER_MS,
  firstAppAddress,
  firstAppPhase,
} from '../../lib/firstApp'
import { copyText } from '../../lib/clipboard'
import { setVisibleInterval } from '../../lib/pageVisibility'
import { urlHost } from '../../lib/urlReachability'
import type { AppListEntry } from '../../types/appDetail'
import { FirstAppStatus } from '../getStarted/FirstAppStatus'
import { LoadError } from '../LoadError'
import { useDomainUrl } from '../overview/useAppUrl'
import { QrCode } from '../security/QrCode'

// A phone cannot open an address that only means "this computer".
const THIS_COMPUTER = /^(localhost|.+\.localhost|127\.|\[?::1)/

/** The status with ways to open the address elsewhere. */
function LiveAddress({
  app,
  qr,
  children,
}: {
  app: AppListEntry
  qr: boolean
  children: ReactNode
}) {
  const { t } = useTranslation('onboarding')
  const { data: network } = useAppNetwork(app.name)
  const { data: urls } = useAppUrls(app.name)
  const toUrl = useDomainUrl()
  const url = firstAppAddress(
    app,
    network,
    urls,
    window.location.hostname,
    true,
    toUrl,
  )?.url
  const onPhone = url && qr && !THIS_COMPUTER.test(urlHost(url) ?? '')
  return (
    <>
      <div className="min-w-0 flex-1 basis-72 space-y-3">
        {children}
        {url ? (
          <div className="flex flex-wrap items-center gap-3">
            <Button
              size="sm"
              variant="outline"
              className="max-sm:min-h-11"
              onClick={() => {
                void copyText(url, undefined, { title: t('first.copied') })
              }}
            >
              <CopyGlassIcon aria-hidden="true" size="1.2em" />
              {t('first.copy')}
            </Button>
            {onPhone ? (
              <p className="text-sm text-muted-foreground">
                {t('live.qrHint')}
              </p>
            ) : null}
          </div>
        ) : null}
      </div>
      {onPhone ? (
        <QrCode value={url} label={t('live.qrLabel', { name: app.name })} />
      ) : null}
    </>
  )
}

/** AppLive follows one app from deploying to its live address, or to the reason it did not start. */
export function AppLive({
  name,
  since,
  qr = false,
}: {
  name: string
  since: number
  /** Adds a QR code so the page can be opened on a phone. */
  qr?: boolean
}) {
  const { t } = useTranslation('onboarding')
  const apps = useQuery({
    ...appListQueryOptions(),
    refetchInterval: (q) =>
      (q.state.data ?? []).find((a) => a.name === name)?.status.variant ===
      'success'
        ? false
        : APP_POLL_INTERVAL_MS,
  })
  const [now, setNow] = useState(since)
  // A tick lets a stuck deploy turn slow without new data.
  useEffect(() => {
    const tick = () => setNow(Date.now())
    tick()
    const stop = setVisibleInterval(tick, APP_POLL_INTERVAL_MS)
    return () => stop()
  }, [])
  const app = (apps.data ?? []).find((a) => a.name === name)
  if (!app && apps.isError) {
    return <LoadError error={apps.error} onRetry={() => void apps.refetch()} />
  }
  // The list can lag the deploy; long after, the app was removed.
  if (!app) {
    const gone = apps.isSuccess && now - since > APP_SLOW_AFTER_MS
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t(gone ? 'live.gone' : 'sample.starting', { name })}{' '}
        {gone ? null : (
          <Link
            to="/apps/$name"
            params={{ name }}
            className="font-medium text-foreground underline underline-offset-4"
          >
            {t('sample.view')}
          </Link>
        )}
      </p>
    )
  }
  const phase = firstAppPhase(app, since, now, APP_SLOW_AFTER_MS)
  return (
    <div className="flex flex-wrap items-start gap-5" aria-live="polite">
      {phase === 'live' ? (
        <LiveAddress app={app} qr={qr}>
          <FirstAppStatus app={app} phase={phase} />
        </LiveAddress>
      ) : (
        <div className="min-w-0 flex-1 basis-72">
          <FirstAppStatus app={app} phase={phase} />
        </div>
      )}
    </div>
  )
}

// ref: 73fe8c00b60a
