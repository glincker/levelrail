import { useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { useBrand } from '../../hooks/useBrand'
import type { UrlReachability } from '../../lib/urlReachability'
import { useAppLanOpen } from '../../queries/appLanOpen'
import { useAppUrls } from '../../queries/appUrls'
import { StudioMark } from '../StudioMark'
import { QrPlaceholder } from '../security/QrPlaceholder'
import { downloadQrSvg } from '../security/downloadQr'
import { AppLanOpenControls } from './AppLanOpenControls'
import { AppQrTile } from './AppQrTile'
import { qrLockKey } from './qrLock'
import { ClipReveal } from '@/components/ui/ClipReveal'

const SIZE = 192

/** Branded QR for one address, or a locked placeholder that says why and how to unlock it. */
export function AppQrPanel({
  appName,
  url,
  shareUrl,
  reach,
}: {
  appName: string
  url: string
  shareUrl: string | null
  reach: UrlReachability
}) {
  const { t } = useTranslation('appSetup')
  const { t: tStatus } = useTranslation('appOverview')
  const brand = useBrand()
  const { data: urls } = useAppUrls(appName)
  const [useLan, setUseLan] = useState(false)
  const [copied, setCopied] = useState(false)
  const tile = useRef<HTMLDivElement>(null)
  // Only an address the server reports as answering on the private network is offered.
  const lan =
    !shareUrl && reach.state === 'local_only'
      ? urls?.addresses.find(
          (a) => a.kind === 'lan' && a.reachable_hint === 'reachable',
        )?.url
      : undefined
  const { data: net } = useAppLanOpen(
    appName,
    !shareUrl || reach.state === 'local_only',
  )
  // The code unblurs for an opening only once the address really answers.
  const opened = net?.active && net.ready ? net.url : undefined
  const encoded = shareUrl ?? opened ?? (useLan ? (lan ?? null) : null)
  const target = encoded ?? url
  const why = tStatus(`status.qr.locked.${qrLockKey(reach)}`)
  let note = why
  if (shareUrl) {
    note =
      reach.state === 'reachable' || reach.state === 'asleep'
        ? t('launch.body')
        : tStatus('status.qr.fallback')
  } else if (encoded) {
    note = tStatus('status.qr.lanNote')
  }
  return (
    <div className="flex flex-col items-center gap-3 text-center">
      {encoded ? (
        <div ref={tile}>
          <AppQrTile value={encoded} size={SIZE} />
        </div>
      ) : (
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                type="button"
                aria-label={`${tStatus('status.qr.lockedLabel')}. ${why}`}
                className="rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
              />
            }
          >
            <QrPlaceholder className="size-36" />
          </TooltipTrigger>
          <TooltipContent>{why}</TooltipContent>
        </Tooltip>
      )}
      <p className="text-xs text-muted-foreground" role="status">
        {note}
      </p>
      <p className="w-full truncate text-sm">
        <ClipReveal text={target} />
        {target}
      </p>
      {net ? <AppLanOpenControls appName={appName} state={net} /> : null}
      <div className="flex flex-wrap justify-center gap-2">
        <Button
          type="button"
          size="sm"
          onClick={() =>
            void navigator.clipboard.writeText(target).then(() => {
              setCopied(true)
            })
          }
        >
          {copied ? t('launch.copied') : t('launch.copy')}
        </Button>
        {encoded ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              const svg = tile.current?.querySelector('svg[role="img"]')
              if (svg instanceof SVGSVGElement) {
                downloadQrSvg(svg, `${appName}-qr.svg`)
              }
            }}
          >
            <DownloadGlassIcon className="size-4" aria-hidden="true" />
            {tStatus('status.qr.download')}
          </Button>
        ) : null}
        {shareUrl ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() =>
              void navigator.clipboard.writeText(
                `${t('launch.shareText', { name: appName })} ${shareUrl}`,
              )
            }
          >
            {t('launch.share')}
          </Button>
        ) : (
          <>
            {lan ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                aria-pressed={useLan}
                onClick={() => {
                  setUseLan((v) => !v)
                  setCopied(false)
                }}
              >
                {tStatus(useLan ? 'status.qr.lanHide' : 'status.qr.lanShow')}
              </Button>
            ) : null}
            <Button
              size="sm"
              variant="outline"
              render={
                <Link to="/apps/$name/domains" params={{ name: appName }} />
              }
            >
              {tStatus('status.qr.addDomain')}
            </Button>
          </>
        )}
      </div>
      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <span className="font-medium">{brand.Name}</span>
        <span aria-hidden="true">|</span>
        <StudioMark className="size-3" />
        <span>GLINR Studios</span>
      </p>
    </div>
  )
}
