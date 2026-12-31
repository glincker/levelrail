import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { TONE, type Tone } from '@/components/kit/tone'
import { LoadError } from '@/components/LoadError'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatAge } from '@/lib/format'
import { cn } from '@/lib/utils'
import { fetchDeploymentPage } from '../../../queries/deployments'
import { ApiError, readErrorMessage } from '../../../lib/apiError'
import { EMPTY_FILTERS } from '../../../lib/deploymentFilters'
import type {
  DeploymentStatus,
  DeploymentsSummary,
} from '../../../types/deployment'
import { Panel } from './Panel'

const RECENT = 4
const REFRESH_MS = Number(import.meta.env.VITE_OVERVIEW_REFRESH_MS ?? 30_000)

const TONES: Partial<Record<DeploymentStatus, Tone>> = {
  ready: 'success',
  failed: 'danger',
  refused: 'danger',
  building: 'info',
  queued: 'neutral',
  awaiting_approval: 'warning',
  held: 'warning',
}

async function fetchSummary(
  project: string,
  signal?: AbortSignal,
): Promise<DeploymentsSummary> {
  const params = new URLSearchParams({ project })
  const res = await fetch(`/api/v1/deployments/summary?${params.toString()}`, {
    signal,
  })
  if (!res.ok)
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `deployments summary failed: ${res.status}`),
    )
  return (await res.json()) as DeploymentsSummary
}

// Daily deploy bars; failures are drawn at the base of each bar.
function DayBars({ days }: { days: DeploymentsSummary['per_day'] }) {
  const max = Math.max(1, ...days.map((d) => d.total))
  const height = (n: number) => (n / max) * 40
  return (
    <svg
      viewBox={`0 0 ${days.length * 10} 40`}
      preserveAspectRatio="none"
      className="h-16 w-full"
      aria-hidden="true"
    >
      {days.map((d, i) => (
        <g key={d.date}>
          <rect
            x={i * 10 + 1}
            y={40 - Math.max(1, height(d.total))}
            width={8}
            height={Math.max(1, height(d.total))}
            rx={1}
            className="fill-muted-foreground/40"
          />
          <rect
            x={i * 10 + 1}
            y={40 - height(d.failed)}
            width={8}
            height={height(d.failed)}
            rx={1}
            className="fill-destructive"
          />
        </g>
      ))}
    </svg>
  )
}

export function OverviewDeploys({ projectId }: { projectId: string }) {
  const t = useUntypedNamespaceT('canvas')
  const summary = useQuery({
    queryKey: ['deployments', 'overview-summary', projectId],
    queryFn: ({ signal }) => fetchSummary(projectId, signal),
    refetchInterval: REFRESH_MS,
    retry: false,
  })
  const recent = useQuery({
    queryKey: ['deployments', 'overview-recent', projectId],
    queryFn: ({ signal }) =>
      fetchDeploymentPage(EMPTY_FILTERS, '', projectId, signal),
    refetchInterval: REFRESH_MS,
    retry: false,
  })
  // A caller who cannot read deploys just does not get the panel.
  if (!summary.data) return null
  const days = summary.data.per_day ?? []
  const total = days.reduce((n, d) => n + d.total, 0)
  const failed = days.reduce((n, d) => n + d.failed, 0)
  const items = (recent.data?.items ?? []).slice(0, RECENT)

  return (
    <Panel title={t('overview.deploys.title')}>
      <p className="text-sm text-muted-foreground">
        {total === 0
          ? t('overview.deploys.none', { days: days.length })
          : t('overview.deploys.summary', {
              total,
              failed,
              days: days.length,
            })}
      </p>
      {total > 0 ? <DayBars days={days} /> : null}
      {recent.isError && !recent.data ? (
        <LoadError error={recent.error} onRetry={() => void recent.refetch()} />
      ) : null}
      {items.length > 0 ? (
        <ul className="divide-y divide-border">
          {items.map((d) => {
            const tone = TONE[TONES[d.status] ?? 'neutral']
            return (
              <li key={d.id}>
                <div className="flex min-h-10 items-center gap-2 text-sm">
                  <TruncatedText
                    as={Link}
                    text={d.app}
                    tagProps={{ to: '/apps/$name', params: { name: d.app } }}
                    className="flex-1 font-medium hover:underline focus-visible:ring-2 focus-visible:ring-ring"
                  />
                  <Link
                    to="/apps/$name/deploys/$deployId/logs"
                    params={{ name: d.app, deployId: d.id }}
                    aria-label={`${d.app}: ${t(`overview.deploys.status.${d.status}`)}`}
                    className={cn(
                      'rounded font-medium underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring',
                      tone.text,
                    )}
                  >
                    {t(`overview.deploys.status.${d.status}`)}
                  </Link>
                  <span className="text-muted-foreground">
                    {formatAge(d.started_at)}
                  </span>
                </div>
              </li>
            )
          })}
        </ul>
      ) : null}
    </Panel>
  )
}

// ref: c0ec51e26463
