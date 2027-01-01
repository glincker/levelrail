// What is wrong right now, each with the one next step that fixes it.
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { CircleAlertGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useAppListOptional } from '../../queries/apps'
import { MoveToNodeDialog } from '../MoveToNodeDialog'
import { certProblem, needsAttention, type RouteRow } from './proxyModel'
import type { RouteActionKind } from './routeActions'

const SHOWN = 5

export function ProblemsSection({
  rows,
  fronted,
  isRoot,
  onAction,
}: {
  rows: RouteRow[]
  fronted: boolean
  isRoot: boolean
  onAction: (kind: RouteActionKind, row: RouteRow) => void
}) {
  const { t } = useTranslation('proxyPage')
  const apps = useAppListOptional()
  const problems = rows.filter(needsAttention)
  if (rows.length === 0) return null
  if (problems.length === 0) {
    // Never claim reachable for a route nothing has probed.
    const unchecked = rows.filter((r) => r.health === 'unknown').length
    return (
      <p className="flex items-center gap-2 text-sm text-muted-foreground">
        <CircleCheckGlassIcon
          className="size-5 text-tone-success"
          aria-hidden="true"
        />
        {unchecked === 0
          ? t('problems.none')
          : t('problems.unchecked', { total: unchecked })}
      </p>
    )
  }

  const fix = (row: RouteRow) => {
    const net = row.app_row
    if (certProblem(row) && isRoot && (fronted || row.type === 'app')) {
      const kind = fronted ? 'retry' : 'renew'
      return (
        <Button size="sm" onClick={() => onAction(kind, row)}>
          {t(`routes.menu.${kind}`)}
        </Button>
      )
    }
    if (net && !net.reachable) {
      const app = apps.data?.find((a) => a.name === net.app)
      return (
        <MoveToNodeDialog
          kind="app"
          name={net.app}
          currentNodeId={net.node_id}
          volumeCount={app?.volumes?.length ?? 0}
          volumeNames={app?.volumes?.map((v) => v.name) ?? []}
        />
      )
    }
    return (
      <Button size="sm" onClick={() => onAction('check', row)}>
        {t('routes.menu.check')}
      </Button>
    )
  }

  return (
    <section
      aria-label={t('problems.title')}
      className="space-y-2 rounded-xl bg-red-500/10 p-4"
    >
      <h2 className="flex items-center gap-2 text-sm font-semibold">
        <CircleAlertGlassIcon
          className="size-5 text-tone-danger"
          aria-hidden="true"
        />
        {t('problems.title')}
      </h2>
      <ul className="space-y-2">
        {problems.slice(0, SHOWN).map((row) => (
          <li
            key={row.domain}
            className="flex flex-wrap items-center gap-2 text-sm"
          >
            <span className="font-mono">{row.domain}</span>
            <span className="text-muted-foreground">
              {row.reason ||
                (row.app_row?.tls_status === 'expired'
                  ? t('problems.expired')
                  : row.app_row?.tls_status === 'expiring_soon'
                    ? t('problems.expiring')
                    : t('problems.unreachable'))}
            </span>
            <span className="ml-auto flex gap-2">
              {fix(row)}
              <Button
                size="sm"
                variant="outline"
                render={
                  <Link
                    to="/domains/$domain"
                    params={{ domain: row.domain }}
                    search={{ app: row.type === 'app' ? row.app : '' }}
                  />
                }
              >
                {t('edit.open')}
              </Button>
            </span>
          </li>
        ))}
      </ul>
      {problems.length > SHOWN ? (
        <p className="text-xs text-muted-foreground">
          {t('problems.more', { count: problems.length - SHOWN })}
        </p>
      ) : null}
    </section>
  )
}

// ref: af2f89aee302
