import { lazy, Suspense, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { QrCodeGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import type { UrlReachability } from '../../lib/urlReachability'

const AppQrPanel = lazy(() =>
  import('./AppQrPanel').then((m) => ({ default: m.AppQrPanel })),
)

/** QR icon for the URL row; always present, locked inside when a phone cannot open the address. */
export function AppQrButton({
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
  const { t } = useTranslation('appOverview')
  const popup = useRef<HTMLDivElement>(null)
  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('status.qr.open')}
          />
        }
      >
        <QrCodeGlassIcon className="size-5" aria-hidden="true" />
      </PopoverTrigger>
      <PopoverContent
        ref={popup}
        initialFocus={popup}
        align="end"
        className="w-80"
      >
        <Suspense fallback={<div className="h-72" aria-busy="true" />}>
          <AppQrPanel
            appName={appName}
            url={url}
            shareUrl={shareUrl}
            reach={reach}
          />
        </Suspense>
      </PopoverContent>
    </Popover>
  )
}
