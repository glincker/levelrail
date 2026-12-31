import { useQuery } from '@tanstack/react-query'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { fetchApps } from '../queries/apps'
import {
  computeServiceDrift,
  type DriftService,
  type ServiceDrift,
} from '../lib/environmentServiceDrift'
import type { EnvironmentResource } from '../types/environment'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

function Side({
  label,
  service,
  missing,
}: {
  label: string
  service?: DriftService
  missing: string
}) {
  return (
    <div className="min-w-0 rounded-md bg-muted/40 px-2.5 py-1.5">
      <p className="text-xs font-medium text-muted-foreground">{label}</p>
      {service ? (
        <p className="truncate font-mono text-xs">
          <ClipReveal text={service.image} />
          {service.image} x{service.replicas}
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">{missing}</p>
      )}
    </div>
  )
}

function Chips({
  row,
  nameA,
  nameB,
}: {
  row: ServiceDrift
  nameA: string
  nameB: string
}) {
  const t = useUntypedNamespaceT('environments')
  if (!row.a || !row.b) {
    return (
      <Badge variant="destructive">
        {t('compare.services.onlyIn', { name: row.a ? nameA : nameB })}
      </Badge>
    )
  }
  const envCount = row.envOnlyA.length + row.envOnlyB.length
  return (
    <>
      {row.image ? (
        <Badge variant="warning">{t('compare.services.image')}</Badge>
      ) : null}
      {row.replicas ? (
        <Badge variant="warning">{t('compare.services.replicas')}</Badge>
      ) : null}
      {envCount > 0 ? (
        <Badge
          variant="warning"
          title={[...row.envOnlyA, ...row.envOnlyB].join(', ')}
        >
          {t('compare.services.envKeys', { count: envCount })}
        </Badge>
      ) : null}
      {row.drifted ? null : (
        <Badge variant="success">{t('compare.services.inSync')}</Badge>
      )}
    </>
  )
}

// Per-service drift between two environments of one project, from the
// existing apps list (image, replicas, env key names only).
export function EnvironmentServiceDrift({
  projectId,
  a,
  b,
}: {
  projectId: string
  a: EnvironmentResource
  b: EnvironmentResource
}) {
  const t = useUntypedNamespaceT('environments')
  const apps = useQuery({
    queryKey: ['apps', 'list', 'project-compare', projectId] as const,
    queryFn: ({ signal }) => fetchApps('', projectId, signal),
  })
  if (apps.isPending) return <Skeleton className="h-24 w-full" />
  if (apps.isError) {
    return (
      <Banner variant="critical" title={t('compare.services.loadFailed')}>
        <p>{apps.error.message}</p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="mt-2"
          disabled={apps.isFetching}
          onClick={() => void apps.refetch()}
        >
          {t('compare.services.retry')}
        </Button>
      </Banner>
    )
  }
  const list = apps.data
  const rows = computeServiceDrift(
    list.filter((x) => x.environment_id === a.id),
    a.name,
    list.filter((x) => x.environment_id === b.id),
    b.name,
  )
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LayersGlassIcon className="size-5 text-muted-foreground" />
          {t('compare.services.title')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        {rows.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('compare.services.none')}
          </p>
        ) : (
          <ul className="space-y-2" aria-label={t('compare.services.title')}>
            {rows.map((row) => (
              <li
                key={row.key}
                className="grid gap-2 rounded-lg border p-2.5 sm:grid-cols-[minmax(0,10rem)_1fr_1fr_auto] sm:items-center"
              >
                <TruncatedText
                  as="span"
                  text={row.key}
                  className="truncate text-sm font-medium"
                />
                <Side
                  label={a.name}
                  service={row.a}
                  missing={t('compare.missing')}
                />
                <Side
                  label={b.name}
                  service={row.b}
                  missing={t('compare.missing')}
                />
                <div className="flex flex-wrap gap-1.5 sm:justify-end">
                  <Chips row={row} nameA={a.name} nameB={b.name} />
                </div>
              </li>
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

// ref: a7371b5ca5f5
