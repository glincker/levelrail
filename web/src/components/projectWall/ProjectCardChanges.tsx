import { useQueries } from '@tanstack/react-query'
import { SlidersHorizontalGlassIcon, RocketGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { formatDateTime } from '../../lib/formatDate'
import { appChangesKeys, fetchAppChanges } from '../../queries/appChanges'
import type { AppChange } from '../../queries/appChanges'
import { cn } from '@/lib/utils'

const HOURS = 24
// The API defaults to 30 minutes, so ask for the whole day the strip draws.
const WINDOW = '24h'
const HOUR_MS = 3_600_000
const parsed = Number(import.meta.env.VITE_WALL_CHANGES_MAX_APPS)
// One changes call per app, so cap how many apps a card reads.
const MAX_APPS = Number.isFinite(parsed) && parsed > 0 ? parsed : 4

interface Marker extends AppChange {
  app: string
}

const isDeploy = (k: AppChange['kind']) => k === 'deploy' || k === 'rollback'

export function ProjectCardChanges({
  apps,
  enabled,
}: {
  apps: string[]
  enabled: boolean
}) {
  const t = useUntypedNamespaceT('canvas')
  const shown = apps.slice(0, MAX_APPS)
  const results = useQueries({
    queries: shown.map((app) => ({
      queryKey: appChangesKeys.one(app, '', WINDOW),
      queryFn: () => fetchAppChanges(app, '', WINDOW),
      enabled,
      retry: false,
      staleTime: 60_000,
    })),
  })
  // Anchor to the latest fetch so render stays pure and the window tracks refetches.
  const now = Math.max(0, ...results.map((r) => r.dataUpdatedAt))
  const markers: Marker[] = results.flatMap((r, i) =>
    (r.data?.changes ?? [])
      .filter((c) => now - Date.parse(c.at) <= HOURS * HOUR_MS)
      .map((c) => ({ ...c, app: shown[i] ?? '' })),
  )
  if (!enabled || results.some((r) => r.isLoading)) return null
  const buckets: Marker[][] = Array.from({ length: HOURS }, () => [])
  for (const m of markers) {
    const ago = Math.floor((now - Date.parse(m.at)) / HOUR_MS)
    buckets[HOURS - 1 - Math.min(Math.max(ago, 0), HOURS - 1)]?.push(m)
  }
  const deploys = markers.filter((m) => isDeploy(m.kind)).length
  const configs = markers.length - deploys
  const kindLabel = (k: AppChange['kind']) =>
    isDeploy(k) ? t('wall.changes.deploy') : t('wall.changes.config')
  const tip = (list: Marker[]) =>
    list
      .map((m) =>
        t('wall.changes.tip', {
          time: formatDateTime(m.at),
          app: m.app,
          kind: kindLabel(m.kind),
        }),
      )
      .join('\n')
  return (
    <div
      className="flex flex-col gap-1 px-3"
      role="group"
      aria-label={t('wall.changes.strip')}
    >
      <p className="flex flex-wrap items-center gap-x-3 text-xs text-muted-foreground">
        {markers.length === 0 ? (
          <span>{t('wall.changes.none')}</span>
        ) : (
          <>
            {deploys > 0 ? (
              <span className="flex items-center gap-1">
                <RocketGlassIcon aria-hidden="true" className="size-3.5" />
                {t('wall.changes.deploys', { count: deploys })}
              </span>
            ) : null}
            {configs > 0 ? (
              <span className="flex items-center gap-1">
                <SlidersHorizontalGlassIcon
                  aria-hidden="true"
                  className="size-3.5"
                />
                {t('wall.changes.configs', { count: configs })}
              </span>
            ) : null}
            <span>{t('wall.changes.win')}</span>
          </>
        )}
        {apps.length > shown.length ? (
          <span>{t('wall.changes.capped', { count: shown.length })}</span>
        ) : null}
      </p>
      <ul className="grid h-3 grid-cols-[repeat(24,minmax(0,1fr))] items-end gap-px">
        {buckets.map((list, i) => (
          <li
            // Hour slots are positional and never reorder.
            key={i}
            title={list.length > 0 ? tip(list) : undefined}
            aria-label={list.length > 0 ? tip(list) : undefined}
            className={cn(
              'rounded-sm',
              list.length > 0
                ? 'h-3 bg-tone-info-solid'
                : 'h-1 bg-tone-neutral-solid',
            )}
          />
        ))}
      </ul>
    </div>
  )
}

// ref: 4fc665185ea6
