import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { apiRequest } from '../lib/apiRequest'
import { volumeNameFor } from '../lib/volumeName'
import type { PreflightReport } from '../types/preflight'

// The server's preflight id for a VOLUME path the image declares and nothing mounts.
const PREFIX = 'image_volume:'

/** Offers the paths the app's image keeps data in that no volume covers yet. */
export function DeclaredVolumeHint({
  appName,
  volumes,
  onPick,
}: Readonly<{
  appName: string
  volumes: { name: string; container_path: string }[]
  onPick: (name: string, path: string) => void
}>) {
  const { t } = useTranslation('appFiles')
  const mounted = volumes.map((v) => v.container_path)
  const { data } = useQuery({
    queryKey: ['preflight', 'declared-volumes', appName, mounted],
    retry: false,
    staleTime: 60_000,
    queryFn: ({ signal }) =>
      apiRequest<PreflightReport>(
        `/api/v1/apps/${encodeURIComponent(appName)}/preflight`,
        {
          method: 'POST',
          body: {},
          fallbackMessage: 'preflight failed',
          signal,
        },
      ),
  })
  const paths = (data?.checks ?? [])
    .filter((c) => c.id.startsWith(PREFIX))
    .map((c) => c.id.slice(PREFIX.length))
    .filter((p) => !mounted.includes(p))
  if (paths.length === 0) return null
  return (
    <div className="space-y-1.5 text-sm" role="status">
      <p className="flex items-start gap-1.5 text-tone-warning">
        <TriangleAlertGlassIcon size="1.4em" aria-hidden="true" />
        {t('volumes.declared.warning')}
      </p>
      <div className="flex flex-wrap gap-1.5">
        {paths.map((p) => (
          <Button
            key={p}
            type="button"
            size="sm"
            variant="outline"
            className="h-auto max-w-full flex-wrap"
            onClick={() =>
              onPick(
                volumeNameFor(
                  p,
                  volumes.map((v) => v.name),
                ),
                p,
              )
            }
          >
            <span className="font-mono wrap-anywhere">{p}</span>
            <span className="text-muted-foreground">
              {t('volumes.declared.keeps')}
            </span>
          </Button>
        ))}
      </div>
    </div>
  )
}

// ref: be02ca6d2b36
