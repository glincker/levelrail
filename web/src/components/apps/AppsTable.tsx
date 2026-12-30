import { useMemo } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PinGlassIcon, PinGlassOutlineIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { CopyButton } from '@/components/ui/copy-button'
import { appPagePath } from '../../lib/appPins'
import { usePinnedPages } from '../../hooks/usePinnedPages'
import { useDomainUrl } from '../overview/useAppUrl'
import { useUsageReport } from '../../queries/usage'
import { formatMoney } from '../../lib/usageFormat'
import {
  ROW_LINK_OVERLAY,
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import type { AppListEntry } from '../../types/appDetail'
import { CertTruthBadge } from '../CertTruthBadge'
import { RolloutPill } from './RolloutPill'
import type { CertificateStatus } from '../../queries/certificates'
import { PlacementLabel } from '../PlacementLabel'
import { AppRowActions } from '../AppRowActions'
import { StatusLabel } from '../AppRow'
import { ManagedByStackTag } from '../stacks/ManagedByStackNotice'
import { FailureReason } from './AppFailure'
import { AppLogo, AppMetaChips } from './AppMetaChips'
import {
  ErrorCell,
  LastDeployCell,
  P95Cell,
  TrafficSpark,
} from './AppMetricCells'
import { AppQuickActions } from './AppQuickActions'
import { useAppRowMetrics } from './useAppRowMetrics'
import { ClipReveal } from '@/components/ui/ClipReveal'

type MetricKind = 'traffic' | 'p95' | 'errors' | 'deployed'

// One query per app (deduped by key) feeds all four metric columns.
function MetricCell({ app, kind }: { app: AppListEntry; kind: MetricKind }) {
  const metrics = useAppRowMetrics(app.name, true)
  switch (kind) {
    case 'traffic':
      return <TrafficSpark metrics={metrics} name={app.name} />
    case 'p95':
      return <P95Cell metrics={metrics} />
    case 'errors':
      return <ErrorCell metrics={metrics} />
    case 'deployed':
      return <LastDeployCell metrics={metrics} />
  }
}

function RowShortcuts({ app }: { app: AppListEntry }) {
  const { t } = useTranslation('appPins')
  const pins = usePinnedPages()
  const pinned = pins.isPinned(appPagePath(app.name))
  const domain = app.domains?.[0]
  const domainUrl = useDomainUrl(Boolean(domain))
  return (
    <span className="relative z-10 flex items-center">
      {domain ? (
        <CopyButton
          value={domainUrl(domain)}
          variant="ghost"
          className="max-lg:hidden"
          aria-label={t('copyUrlFor', { name: app.name })}
        />
      ) : null}
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        className={pinned ? 'text-foreground' : 'text-muted-foreground/60'}
        aria-pressed={pinned}
        aria-label={t('pinFor', { name: app.name })}
        onClick={() => pins.toggle(appPagePath(app.name), app.name)}
      >
        {pinned ? (
          <PinGlassIcon size="1.4em" aria-hidden="true" />
        ) : (
          <PinGlassOutlineIcon size="1.4em" aria-hidden="true" />
        )}
      </Button>
    </span>
  )
}

export function AppsTable({
  apps,
  staticNames,
  certsByApp,
  selected,
  onSelect,
}: {
  apps: readonly AppListEntry[]
  staticNames: ReadonlySet<string>
  certsByApp?: ReadonlyMap<string, CertificateStatus>
  selected: readonly string[]
  onSelect: (name: string, checked: boolean) => void
}) {
  const { t } = useTranslation('common')
  const { data: usage } = useUsageReport('mtd')
  // No column until prices exist, so an unconfigured instance shows no zeroes.
  const costColumns = useMemo<ResponsiveColumn<AppListEntry>[]>(() => {
    if (!usage?.configured) return []
    const totals = new Map(
      usage.resources
        .filter((g) => g.kind === 'app')
        .map((g) => [g.name, g.total]),
    )
    return [
      {
        id: 'cost',
        header: t('appsList.colCost'),
        priority: 3,
        width: 'w-24',
        cell: (app) => {
          const total = totals.get(app.name)
          return (
            <span className="text-sm tabular-nums">
              {total === undefined ? '-' : formatMoney(total, usage.currency)}
            </span>
          )
        },
      },
    ]
  }, [t, usage])
  const columns = useMemo<ResponsiveColumn<AppListEntry>[]>(
    () => [
      {
        id: 'name',
        primary: true,
        header: t('appsList.colName'),
        cell: (app) => (
          <span className="flex min-w-0 flex-col gap-0.5">
            <span className="flex min-w-0 items-center gap-2">
              {staticNames.has(app.name) ? (
                <Link
                  to="/pages/$name"
                  params={{ name: app.name }}
                  className={`max-sm:min-h-8 max-sm:py-1 truncate text-sm font-medium text-foreground ${ROW_LINK_OVERLAY}`}
                >
                  <ClipReveal text={app.name} />
                  {app.name}
                </Link>
              ) : (
                <Link
                  to="/apps/$name"
                  params={{ name: app.name }}
                  className={`max-sm:min-h-8 max-sm:py-1 truncate text-sm font-medium text-foreground ${ROW_LINK_OVERLAY}`}
                >
                  <ClipReveal text={app.name} />
                  {app.name}
                </Link>
              )}
              <StatusLabel status={app.status} since={app.sleep?.since} />
              <RolloutPill rollout={app.summary?.rollout} />
            </span>
            <span className="flex min-w-0 items-center gap-x-2 overflow-hidden">
              <FailureReason
                status={app.status}
                name={app.name}
                isStatic={staticNames.has(app.name)}
              />
              <AppMetaChips app={app} isStatic={staticNames.has(app.name)} />
              <ManagedByStackTag stack={app.managed_by_stack} />
            </span>
          </span>
        ),
      },
      {
        id: 'node',
        hideInCard: true,
        header: t('appsList.colNode'),
        priority: 2,
        width: 'w-44',
        cell: (app) => (
          <span className="block min-w-0 truncate">
            <ClipReveal text={app.node_name ?? app.node_id} />
            <PlacementLabel
              nodeId={app.node_id}
              nodeName={app.node_name}
              nodeIsLocal={app.node_is_local}
              className="text-sm"
            />
          </span>
        ),
      },
      {
        id: 'tls',
        hideInCard: true,
        header: t('appsList.colTls'),
        priority: 2,
        width: 'w-32',
        cell: (app) =>
          certsByApp?.get(app.name) ? (
            <CertTruthBadge
              cert={certsByApp.get(app.name)}
              showRenewal={false}
            />
          ) : (
            <span className="text-sm text-muted-foreground">
              {app.domains?.length
                ? t('appsList.tlsNoCert')
                : t('appsList.tlsNone')}
            </span>
          ),
      },
      {
        id: 'traffic',
        hideInCard: true,
        header: t('appsList.colTraffic'),
        priority: 2,
        width: 'w-28',
        cell: (app) => <MetricCell app={app} kind="traffic" />,
      },
      {
        id: 'p95',
        hideInCard: true,
        header: t('appsList.colP95'),
        priority: 2,
        width: 'w-20',
        cell: (app) => <MetricCell app={app} kind="p95" />,
      },
      {
        id: 'errors',
        hideInCard: true,
        header: t('appsList.colErrors'),
        priority: 3,
        width: 'w-20',
        cell: (app) => <MetricCell app={app} kind="errors" />,
      },
      {
        id: 'deployed',
        header: t('appsList.colDeployed'),
        priority: 3,
        width: 'w-28',
        cell: (app) => <MetricCell app={app} kind="deployed" />,
      },
      ...costColumns,
    ],
    [t, staticNames, certsByApp, costColumns],
  )
  return (
    <ResponsiveTable
      tableId="apps"
      rows={apps}
      columns={columns}
      getRowId={(app) => app.name}
      ariaLabel={t('appsList.tableLabel')}
      leading={{
        header: <span className="sr-only">{t('foundation.table.select')}</span>,
        width: 'w-24',
        cell: (app) => (
          <span className="relative z-10 flex items-center gap-3">
            <Checkbox
              checked={selected.includes(app.name)}
              aria-label={t('appsList.selectApp', { name: app.name })}
              onCheckedChange={(checked) => {
                onSelect(app.name, checked)
              }}
            />
            <AppLogo image={app.image} />
          </span>
        ),
      }}
      renderActions={(app) => (
        <span className="flex items-center">
          <RowShortcuts app={app} />
          <AppQuickActions app={app} />
          <AppRowActions app={app} />
        </span>
      )}
    />
  )
}
