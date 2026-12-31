import { DownloadGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { databaseInsightUrl } from '../../queries/databaseInsights'

export function DatabaseDownloadLink({
  databaseName,
  path,
  label,
  className,
}: {
  databaseName: string
  path: string
  label: string
  className?: string
}) {
  return (
    <a
      href={databaseInsightUrl(databaseName, path)}
      download
      className={`${buttonVariants({ variant: 'outline', size: 'sm' })} ${className ?? ''}`}
    >
      <DownloadGlassIcon size="1.4em" aria-hidden="true" />
      {label}
    </a>
  )
}
