import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { approvalDestination } from '../lib/approvalDestination'
import { useBrand } from '../hooks/useBrand'

const BrandQr = lazy(() => import('./security/BrandQr'))

export function ApprovalQr({ sample = false }: { sample?: boolean }) {
  const { t } = useTranslation('signIn')
  const brand = useBrand()
  const url = approvalDestination(
    sample ? 'https://dashboard.example.invalid' : window.location.origin,
  )
  if (!url) return null
  return (
    <div className="flex flex-col items-center gap-2">
      <Suspense fallback={null}>
        <div className="rounded-2xl bg-white p-1 shadow-(--glinr-elev-3) ring-1 ring-black/5">
          <BrandQr
            value={url.href}
            label={t('approvalCard.pageTitle')}
            size={172}
            logoSvg={brand.LogoSVG}
          />
        </div>
        <span className="max-w-full break-all font-mono text-xs text-muted-foreground">
          {url.host}
        </span>
      </Suspense>
    </div>
  )
}

// ref: 7b85314e6299
