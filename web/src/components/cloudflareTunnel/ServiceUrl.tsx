import { useTranslation } from 'react-i18next'
import { CopyButton } from '@/components/ui/copy-button'

/** One service URL to paste into Cloudflare. */
export function ServiceUrl({
  url,
  label,
}: Readonly<{ url: string; label: string }>) {
  const { t } = useTranslation('cloudflareTunnel')
  return (
    <div className="flex flex-wrap items-center gap-2 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <code className="rounded bg-muted px-1.5 py-0.5 font-mono text-sm break-all text-foreground">
        {url}
      </code>
      <CopyButton value={url} aria-label={t('copyUrl', { url })} />
    </div>
  )
}
