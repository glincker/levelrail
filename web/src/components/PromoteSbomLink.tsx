import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon } from '@thesvg/ui-react'

// Download link for the stored SBOM of the image being promoted; nothing renders when the image has none.
export function PromoteSbomLink({ href }: Readonly<{ href?: string }>) {
  const { t } = useTranslation('environments')
  if (!href) return null
  return (
    <a
      href={href}
      className="inline-flex items-center gap-1 text-xs text-muted-foreground underline-offset-2 hover:underline"
    >
      <DownloadGlassIcon className="size-3" aria-hidden="true" />
      {t('promoteSbom.link')}
    </a>
  )
}

// ref: 2aaae6f532b2
