import { Suspense, lazy } from 'react'
import { useTranslation } from 'react-i18next'
import { Skeleton } from '@/components/ui/skeleton'
import { useBrand } from '../../hooks/useBrand'

// Lazy so the QR encoder stays out of the main bundle.
const BrandQr = lazy(() => import('../security/BrandQr'))

/** The branded code on its white tile, readable by scanners in either theme. */
export function AppQrTile({ value, size }: { value: string; size: number }) {
  const { t } = useTranslation('appSetup')
  const brand = useBrand()
  return (
    <span
      data-testid="app-qr"
      className="block shrink-0 overflow-hidden rounded-lg border border-border bg-white"
    >
      <Suspense
        fallback={
          <Skeleton
            className="size-24"
            role="img"
            aria-label={t('launch.qrLoading')}
          />
        }
      >
        <BrandQr
          value={value}
          size={size}
          label={t('launch.qrLabel')}
          logoSvg={brand.LogoSVG}
        />
      </Suspense>
    </span>
  )
}

// ref: 980aebdf7ba4
