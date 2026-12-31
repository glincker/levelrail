import { Link } from '@tanstack/react-router'
import { GitBranchGlassIcon, PackageGlassIcon } from '@thesvg/ui-react'
import { Card } from '@/components/ui/card'
import { buttonVariants } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useAbilities } from '../../hooks/useAbilities'
import { brandSurfaceClass, engineBrand } from '../../lib/engineBrand'
import { formatRelativeTime } from '../../lib/relativeTime'
import { deployLogsPath } from '../../queries/deployments'
import { AppLogo } from '../apps/AppMetaChips'
import { BrandIcon } from '../BrandIcon'
import { CreateProjectDialog } from '../CreateProjectDialog'
import { MoveToProjectDialog } from '../MoveToProjectDialog'
import { RECENT_SHOWN, UNASSIGNED_SHOWN, type BoardData } from './boardData'
import { useTranslation } from 'react-i18next'
import { statusText } from '../../lib/statusText'

const DOT: Record<string, string> = {
  success: 'bg-tone-success-solid',
  destructive: 'bg-tone-danger-solid',
}

const Dot = ({ variant }: { variant: string }) => (
  <span
    aria-hidden="true"
    className={cn(
      'size-2 shrink-0 rounded-full',
      DOT[variant] ?? 'bg-tone-neutral-solid',
    )}
  />
)

export function UnassignedCard({ data }: { data: BoardData }) {
  const t = useUntypedNamespaceT('canvas')
  const { can } = useAbilities()
  useTranslation('statusText', { useSuspense: false })
  const rows = [
    ...data.apps
      .filter((a) => !a.project_id)
      .map((a) => ({
        kind: 'app' as const,
        name: a.name,
        status: a.status,
        logo: <AppLogo image={a.image} icon={a.icon} />,
      })),
    ...data.databases
      .filter((d) => !d.project_id)
      .map((d) => {
        const brand = engineBrand(d.engine)
        return {
          kind: 'database' as const,
          name: d.name,
          status: d.status,
          logo: (
            <span className="flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted">
              {brand ? (
                <BrandIcon
                  name={brand}
                  className={cn('size-4', brandSurfaceClass(brand))}
                />
              ) : null}
            </span>
          ),
        }
      }),
  ]
  if (rows.length === 0) return null
  const more = rows.length - UNASSIGNED_SHOWN
  return (
    <Card size="sm" className="h-full gap-2 border-dashed px-3">
      <h2 className="text-sm font-semibold">
        {t('board.unassigned.title', { count: rows.length })}
      </h2>
      <ul className="space-y-2">
        {rows.slice(0, UNASSIGNED_SHOWN).map((r) => (
          <li key={`${r.kind}:${r.name}`} className="flex items-center gap-2">
            {r.logo}
            <Dot variant={r.status.variant} />
            <Link
              to={r.kind === 'app' ? '/apps/$name' : '/databases/$name'}
              params={{ name: r.name }}
              className="min-w-0 flex-1 rounded-sm text-sm hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              <TruncatedText text={r.name} />
              <span className="sr-only">{statusText(r.status.label)}</span>
            </Link>
            {can('write') ? (
              <MoveToProjectDialog kind={r.kind} name={r.name} />
            ) : null}
          </li>
        ))}
      </ul>
      {more > 0 ? (
        <Link to="/apps" className="text-xs text-muted-foreground underline">
          {t('board.unassigned.more', { count: more })}
        </Link>
      ) : null}
    </Card>
  )
}

export function NewProjectTile() {
  const t = useUntypedNamespaceT('canvas')
  const link = cn(buttonVariants({ variant: 'ghost', size: 'sm' }))
  return (
    <div className="flex h-full min-h-48 flex-col items-center justify-center gap-3 rounded-xl border-2 border-dashed border-border bg-muted/20 p-4 text-center">
      <div aria-hidden="true" className="flex items-center gap-2">
        <span className="size-9 rounded-lg border-2 border-dashed border-muted-foreground/40" />
        <span className="w-6 border-t-2 border-dashed border-muted-foreground/40" />
        <span className="size-9 rounded-lg border-2 border-dashed border-muted-foreground/40" />
      </div>
      <p className="text-sm text-muted-foreground">{t('board.tile.text')}</p>
      <CreateProjectDialog />
      <div className="flex flex-wrap justify-center gap-1">
        <Link to="/apps/new" search={{ from: 'git' }} className={link}>
          <GitBranchGlassIcon className="size-4" aria-hidden="true" />
          {t('board.tile.repo')}
        </Link>
        <Link to="/templates" className={link}>
          <PackageGlassIcon className="size-4" aria-hidden="true" />
          {t('board.tile.template')}
        </Link>
      </div>
    </div>
  )
}

export function RecentDeploys({ data }: { data: BoardData }) {
  const t = useUntypedNamespaceT('canvas')
  const rows = data.deploys.slice(0, RECENT_SHOWN)
  if (rows.length === 0) return null
  return (
    <Card size="sm" className="gap-2 px-3">
      <h2 className="text-sm font-semibold">{t('board.recent.title')}</h2>
      <ul className="divide-y divide-border">
        {rows.map((d) => (
          <li key={d.id} className="flex items-center gap-2 py-1.5 text-sm">
            <Dot
              variant={
                d.status === 'failed'
                  ? 'destructive'
                  : d.status === 'ready'
                    ? 'success'
                    : 'muted'
              }
            />
            <Link
              {...deployLogsPath(d)}
              className="min-w-0 flex-1 rounded-sm hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              <TruncatedText text={d.app} />
            </Link>
            <span className="text-xs text-muted-foreground">
              {t(`board.status.${d.status}`, { defaultValue: d.status })}
            </span>
            <time
              dateTime={d.started_at}
              className="shrink-0 text-xs text-muted-foreground"
            >
              {formatRelativeTime(d.started_at)}
            </time>
          </li>
        ))}
      </ul>
    </Card>
  )
}

// ref: 87abc38b3e4d
