import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ChevronRightGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { DataTableCard } from '@/components/ui/data-table-card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  TABLE_NUMERIC,
} from '@/components/ui/table'
import { cn } from '@/lib/utils'
import {
  useFirewallBreakdown,
  type FwBreakdown,
  type FwGroup,
  type FwNumbers,
  type FwRange,
  type FwSelection,
} from '../../queries/firewallEdge'
import { formatCount } from './firewallFormat'
import { LoadError } from './LoadError'

interface Row {
  id: string
  label: string
  hint?: string
  group: FwGroup
  /** Absent when the row cannot be picked as a filter. */
  select?: FwSelection
}

function CacheCell({
  numbers,
  enabled,
  app,
}: {
  numbers: FwNumbers
  enabled: boolean
  /** Set on app rows, where the cache can be turned on. */
  app?: string
}) {
  const { t } = useTranslation('firewall')
  if (enabled) {
    return (
      <span className="inline-flex flex-col items-end">
        <span className="font-medium">
          {t('breakdown.hits', {
            percent: Math.round(numbers.cache_hit_rate * 100),
          })}
        </span>
        <span className="text-xs text-muted-foreground">
          {t('breakdown.cachedVsOrigin', {
            cached: formatCount(numbers.cached),
            origin: formatCount(numbers.origin),
          })}
        </span>
      </span>
    )
  }
  if (app) {
    return (
      <Link
        to="/apps/$name/cache"
        params={{ name: app }}
        aria-label={t('breakdown.turnOnCacheFor', { app })}
        className="font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        {t('breakdown.turnOnCache')}
      </Link>
    )
  }
  return (
    <span className="text-muted-foreground">{t('breakdown.cacheOff')}</span>
  )
}

function NumberCells({ n }: { n: FwNumbers }) {
  return (
    <>
      {[n.requests, n.blocked, n.bots, n.errors].map((v, i) => (
        <TableCell
          key={i}
          className={cn(TABLE_NUMERIC, v === 0 && 'text-muted-foreground')}
        >
          {formatCount(v)}
        </TableCell>
      ))}
    </>
  )
}

function useRows(data: FwBreakdown | undefined): Row[] {
  const { t } = useTranslation('firewall')
  if (!data) return []
  const rows: Row[] = data.apps.map((g) => ({
    id: `app:${g.app ?? ''}`,
    label: g.app ?? '',
    group: g,
    select: { app: g.app },
  }))
  const extra: (Omit<Row, 'group'> & { group?: FwGroup })[] = [
    {
      id: 'domains',
      label: t('scope.otherDomains'),
      group: data.other_domains,
    },
    {
      id: 'overflow',
      label: t('breakdown.overflow'),
      hint: t('breakdown.overflowHint'),
      group: data.overflow,
    },
    {
      id: 'platform',
      label: t('scope.platform'),
      hint: t('breakdown.platformHint'),
      group: data.platform,
      select: { source: 'platform' },
    },
    {
      id: 'direct',
      label: t('breakdown.direct'),
      hint: t('breakdown.directHint'),
      group: data.direct,
      select: { source: 'other' },
    },
    {
      id: 'unknown',
      label: t('breakdown.unknown'),
      hint: t('breakdown.unknownHint'),
      group: data.unknown,
      select: { source: 'other' },
    },
  ]
  for (const { group, ...row } of extra) if (group) rows.push({ ...row, group })
  return rows
}

/** BreakdownCard compares apps side by side and keeps Levelrail's own traffic on its own row. */
export function BreakdownCard({
  range,
  onSelect,
}: {
  range: FwRange
  onSelect: (next: FwSelection) => void
}) {
  const { t } = useTranslation('firewall')
  const { data, error, refetch } = useFirewallBreakdown(range)
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set())
  const rows = useRows(data)

  if (error) {
    return <LoadError error={error} compact onRetry={() => void refetch()} />
  }
  if (!data) return <Skeleton aria-hidden="true" className="h-48 w-full" />

  function toggle(id: string) {
    setOpen((prev) => {
      const next = new Set(prev)
      if (!next.delete(id)) next.add(id)
      return next
    })
  }

  return (
    <DataTableCard
      title={t('breakdown.title')}
      description={
        data.limited
          ? t('breakdown.limitedDescription')
          : t('breakdown.description')
      }
    >
      {rows.length === 0 ? (
        <p className="px-(--card-spacing) py-8 text-center text-sm text-muted-foreground">
          {t('breakdown.empty')}
        </p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t('breakdown.source')}</TableHead>
              <TableHead className={TABLE_NUMERIC}>
                {t('breakdown.requests')}
              </TableHead>
              <TableHead className={TABLE_NUMERIC}>
                {t('breakdown.blocked')}
              </TableHead>
              <TableHead className={TABLE_NUMERIC}>
                {t('breakdown.bots')}
              </TableHead>
              <TableHead className={TABLE_NUMERIC}>
                {t('breakdown.errors')}
              </TableHead>
              <TableHead className={TABLE_NUMERIC}>
                {t('breakdown.cache')}
              </TableHead>
            </TableRow>
          </TableHeader>
          {rows.map((row) => {
            const { group, select } = row
            const expanded = open.has(row.id)
            return (
              <TableBody key={row.id}>
                <TableRow className="last:border-b">
                  <TableCell>
                    <div className="flex min-w-40 items-center gap-1">
                      {group.domains.length > 0 ? (
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          aria-expanded={expanded}
                          aria-label={t('breakdown.domainsOf', {
                            name: row.label,
                          })}
                          onClick={() => toggle(row.id)}
                        >
                          <ChevronRightGlassIcon
                            size="1.2em"
                            className={cn(
                              'transition-transform motion-reduce:transition-none',
                              expanded && 'rotate-90',
                            )}
                          />
                        </Button>
                      ) : (
                        <span aria-hidden="true" className="w-7 shrink-0" />
                      )}
                      <div className="min-w-0">
                        {select ? (
                          <button
                            type="button"
                            onClick={() => onSelect(select)}
                            className="rounded-sm text-left font-medium underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                          >
                            {row.label}
                          </button>
                        ) : (
                          <span className="font-medium">{row.label}</span>
                        )}
                        {row.hint ? (
                          <p className="text-xs text-muted-foreground">
                            {row.hint}
                          </p>
                        ) : null}
                      </div>
                    </div>
                  </TableCell>
                  <NumberCells n={group} />
                  <TableCell className={TABLE_NUMERIC}>
                    {group.app || group.cache_enabled ? (
                      <CacheCell
                        numbers={group}
                        enabled={group.cache_enabled}
                        app={group.app}
                      />
                    ) : null}
                  </TableCell>
                </TableRow>
                {expanded
                  ? group.domains.map((d) => (
                      <TableRow key={d.domain} className="last:border-b">
                        <TableCell>
                          <button
                            type="button"
                            onClick={() => onSelect({ scope: d.domain })}
                            className="ml-8 block max-w-72 truncate rounded-sm font-mono text-[13px] underline-offset-4 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                          >
                            <ClipReveal text={d.domain} />
                            {d.domain}
                          </button>
                        </TableCell>
                        <NumberCells n={d} />
                        <TableCell className={TABLE_NUMERIC}>
                          {group.app ? (
                            <CacheCell numbers={d} enabled={d.cache_enabled} />
                          ) : null}
                        </TableCell>
                      </TableRow>
                    ))
                  : null}
              </TableBody>
            )
          })}
        </Table>
      )}
      {data.limited || (data.platform?.requests ?? 0) > 0 ? null : (
        <p className="border-t border-border/50 px-(--card-spacing) py-3 text-xs text-muted-foreground">
          {data.dashboard_on_edge
            ? t('breakdown.dashboardQuiet')
            : t('breakdown.dashboardOff')}
        </p>
      )}
    </DataTableCard>
  )
}

// ref: dbef1f9a8427
