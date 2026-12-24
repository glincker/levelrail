import { lazy, Suspense, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { QrCodeGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import type { AppListEntry } from '../../types/appDetail'
import { useDomainUrl } from '../overview/useAppUrl'

const CardQrContent = lazy(() => import('./CardQrContent'))

/** Copy link and phone QR for one app card. */
export default function CardShare({
  app,
  address,
}: Readonly<{ app: AppListEntry; address: string }>) {
  const { t } = useTranslation('appRows')
  const popup = useRef<HTMLDivElement>(null)
  const url = useDomainUrl()(address)
  return (
    <span className="relative z-10 ml-auto flex shrink-0 items-center">
      <CopyButton
        value={url}
        variant="ghost"
        aria-label={t('card.copyLink', { name: app.name })}
      />
      <Popover>
        <PopoverTrigger
          render={
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={t('card.showQr', { name: app.name })}
            />
          }
        >
          <QrCodeGlassIcon className="size-4" aria-hidden="true" />
        </PopoverTrigger>
        <PopoverContent
          ref={popup}
          initialFocus={popup}
          align="end"
          className="w-80"
        >
          <Suspense fallback={<div className="h-72" aria-busy="true" />}>
            <CardQrContent app={app} url={url} />
          </Suspense>
        </PopoverContent>
      </Popover>
    </span>
  )
}

// ref: c91147ba950d
