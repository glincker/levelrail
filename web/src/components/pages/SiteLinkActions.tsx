import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/copy-button'

/** Open and copy for one site URL. Sits above a card-wide link, so both stay clickable. */
export function SiteLinkActions({
  url,
  site,
}: Readonly<{ url: string; site: string }>) {
  const { t } = useTranslation('pagesSites')
  return (
    <span className="relative z-10 inline-flex shrink-0 items-center gap-0.5">
      <Button
        size="icon-sm"
        variant="ghost"
        aria-label={t('siteLinks.open', { name: site })}
        title={url}
        render={<a href={url} target="_blank" rel="noopener noreferrer" />}
      >
        <ExternalLinkGlassIcon className="size-4" aria-hidden="true" />
      </Button>
      <CopyButton
        value={url}
        variant="ghost"
        aria-label={t('siteLinks.copy', { name: site })}
      />
    </span>
  )
}

// ref: e3a34d1f3268
