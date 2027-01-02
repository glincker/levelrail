// The working area: every hostname with its target, certificate and health.
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from '@tanstack/react-router'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { formatDate } from '@/lib/formatDate'
import { STANDALONE_SCOPE } from '../../lib/standaloneDomain'
import type { CertificateStatus } from '../../queries/certificates'
import { needsAttention, type RouteRow } from './proxyModel'
import type { RouteActionKind } from './routeActions'

const HEALTH_BADGE = {
  ok: 'success',
  problem: 'destructive',
  unknown: 'muted',
} as const

// The domain page scope: direct routes live under the standalone pseudo app.
function scopeOf(row: RouteRow): string {
  if (row.type === 'app') return row.app
  return row.type === 'standalone' ? STANDALONE_SCOPE : ''
}

const TLS_BADGE = {
  healthy: 'success',
  expiring_soon: 'warning',
  expired: 'destructive',
} as const

export function RoutesSection({
  rows,
  certificates,
  fronted,
  isRoot,
  onAction,
  onTest,
  onLogs,
  onAdd,
}: {
  rows: RouteRow[]
  certificates: CertificateStatus[]
  fronted: boolean
  isRoot: boolean
  onAction: (kind: RouteActionKind, row: RouteRow) => void
  onTest: (row: RouteRow) => void
  onLogs: (row: RouteRow) => void
  onAdd: () => void
}) {
  const { t } = useTranslation('proxyPage')
  const navigate = useNavigate()
  const [search, setSearch] = useState('')
  const [onlyProblems, setOnlyProblems] = useState(false)
  const problems = rows.filter(needsAttention).length
  const needle = search.trim().toLowerCase()
  const shown = rows.filter(
    (r) =>
      (!onlyProblems || needsAttention(r)) &&
      `${r.domain} ${r.target} ${r.app}`.toLowerCase().includes(needle),
  )

  const columns = useMemo<ResponsiveColumn<RouteRow>[]>(
    () => [
      {
        id: 'domain',
        header: t('routes.domain'),
        primary: true,
        cell: (row) => (
          <Link
            to="/domains/$domain"
            params={{ domain: row.domain }}
            search={{ app: scopeOf(row) }}
            className="font-mono text-sm font-medium break-words hover:underline"
          >
            {row.domain}
          </Link>
        ),
      },
      {
        id: 'target',
        header: t('routes.target'),
        cell: (row) => (
          <span className="flex flex-wrap items-center gap-2">
            <Badge variant="muted">{t(`routes.type.${row.type}`)}</Badge>
            <span className="font-mono text-xs break-all">{row.target}</span>
          </span>
        ),
      },
      {
        id: 'cert',
        header: t('routes.certificate'),
        cell: (row) => {
          const cert = certificates.find((c) => c.domain === row.domain)
          const status = cert?.status ?? row.app_row?.tls_status
          return status ? (
            <span className="flex flex-col items-start gap-0.5">
              <Badge variant={TLS_BADGE[status]}>
                {t(`routes.tls.${status}`)}
              </Badge>
              {cert?.not_after ? (
                <span className="text-xs text-muted-foreground">
                  {t('routes.expires', {
                    date: formatDate(cert.not_after),
                  })}
                </span>
              ) : null}
            </span>
          ) : (
            <span className="text-xs text-muted-foreground">
              {t('routes.tls.none')}
            </span>
          )
        },
      },
      {
        id: 'state',
        header: t('routes.state'),
        cell: (row) => (
          <span className="flex flex-col items-start gap-0.5">
            <Badge variant={HEALTH_BADGE[row.health]}>
              {t(`routes.health.${row.health}`)}
            </Badge>
            {row.reason ? (
              <span className="text-xs text-muted-foreground">
                {row.reason}
              </span>
            ) : null}
          </span>
        ),
      },
    ],
    [t, certificates],
  )

  const menu = (row: RouteRow) => {
    const wildcard = row.domain.startsWith('*')
    const item = (
      id: string,
      onSelect: () => void,
      extra?: { disabled?: boolean; tone?: 'danger' },
    ) => ({ id, label: t(`routes.menu.${id}`), onSelect, ...extra })
    return [
      item(
        'open',
        () => window.open(`https://${row.domain}`, '_blank', 'noopener'),
        { disabled: wildcard },
      ),
      item('test', () => onTest(row), { disabled: wildcard }),
      item('check', () => onAction('check', row)),
      ...(row.type === 'dashboard'
        ? []
        : [item('edit', () => onAction('edit', row))]),
      ...(row.type === 'standalone'
        ? [
            item('paths', () => {
              void navigate({
                to: '/domains/$domain',
                params: { domain: row.domain },
                search: { app: STANDALONE_SCOPE, tab: 'forwarding' },
              })
            }),
          ]
        : []),
      ...(row.type === 'app' ? [item('logs', () => onLogs(row))] : []),
      ...(fronted
        ? [item('retry', () => onAction('retry', row), { disabled: !isRoot })]
        : row.type === 'app'
          ? [item('renew', () => onAction('renew', row), { disabled: !isRoot })]
          : []),
      item('cli', () => onAction('cli', row)),
      ...(row.type === 'dashboard'
        ? []
        : [item('remove', () => onAction('remove', row), { tone: 'danger' })]),
    ]
  }

  return (
    <section aria-labelledby="proxy-routes-title" className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <h2 id="proxy-routes-title" className="mr-auto text-lg font-semibold">
          {t('routes.label')}
        </h2>
        <Button
          variant="ghost"
          size="sm"
          render={<Link to="/domains/certificates" />}
        >
          {t('actions.certs.title')}
        </Button>
        <Button onClick={onAdd}>{t('routes.add')}</Button>
      </div>
      {rows.length === 0 ? (
        <EmptyState
          className="py-10"
          icon={<GlobeGlassIcon className="size-6" />}
          title={t('routes.emptyTitle')}
          description={t('routes.emptyText')}
          action={<Button onClick={onAdd}>{t('routes.add')}</Button>}
        />
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              type="search"
              aria-label={t('routes.search')}
              placeholder={t('routes.search')}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="max-w-xs"
            />
            <div
              role="group"
              aria-label={t('routes.filter')}
              className="flex gap-1"
            >
              <Button
                size="sm"
                variant={onlyProblems ? 'outline' : 'secondary'}
                aria-pressed={!onlyProblems}
                onClick={() => setOnlyProblems(false)}
              >
                {t('routes.all', { count: rows.length })}
              </Button>
              <Button
                size="sm"
                variant={onlyProblems ? 'secondary' : 'outline'}
                aria-pressed={onlyProblems}
                onClick={() => setOnlyProblems(true)}
              >
                {t('routes.onlyProblems', { count: problems })}
              </Button>
            </div>
          </div>
          {shown.length === 0 ? (
            <p className="rounded-xl bg-muted p-4 text-sm">
              {t('routes.noMatch')}
            </p>
          ) : (
            <ResponsiveTable
              rows={shown}
              columns={columns}
              getRowId={(row) => row.domain}
              ariaLabel={t('routes.label')}
              actions={menu}
              actionsLabel={(row) =>
                t('routes.actionsFor', { domain: row.domain })
              }
            />
          )}
        </>
      )}
    </section>
  )
}

// ref: e96cdeeef0ea
