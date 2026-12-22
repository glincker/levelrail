import { Link } from '@tanstack/react-router'
import { FolderGlassIcon } from '@thesvg/ui-react'
import { BrandIcon } from '../BrandIcon'
import { brandSurfaceClass, engineBrand } from '../../lib/engineBrand'
import { formatRelativeTime } from '../../lib/relativeTime'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import type { ProjectResource } from '../../types/projectDetail'
import { cn } from '@/lib/utils'
import { ProjectGroupFolders } from '../projectGroups/ProjectGroupFolders'
import { ProjectGroupsDialog } from '../projectGroups/ProjectGroupsDialog'
import { useProjectGroups } from '../../queries/projectGroups'
import { MiniMap } from './MiniMap'
import { summarize, useWallTopology } from './wallTopology'
import { useInViewOnce } from './useInViewOnce'
import { ProjectCardChanges } from './ProjectCardChanges'
import { ClipReveal } from '@/components/ui/ClipReveal'

const MAX_LOGOS = 3

export function ProjectWallCard({
  project,
  list,
}: {
  project: ProjectResource
  list: boolean
}) {
  const t = useUntypedNamespaceT('canvas')
  const { ref, seen } = useInViewOnce<HTMLAnchorElement>()
  const topo = useWallTopology(project.id, seen)
  const groups = useProjectGroups(project.id, seen).data ?? []
  const graph = topo.data
  const summary = graph ? summarize(graph) : null
  const facts = project.summary
  const brands = [
    ...new Set(
      (facts?.stack ?? [])
        .map((k) => engineBrand(k))
        .filter((b): b is NonNullable<typeof b> => b !== null),
    ),
  ].slice(0, MAX_LOGOS)
  const envs = facts?.environments ?? []
  const appNames = (graph?.nodes ?? [])
    .filter((n) => n.kind === 'app')
    .map((n) => n.label)
  return (
    <div className="flex min-w-0 flex-col gap-1 rounded-lg border border-border bg-card pb-2 hover:border-state-selected-border">
      <Link
        ref={ref}
        to="/projects/$id"
        params={{ id: project.id }}
        className={cn(
          'group flex min-w-0 gap-3 rounded-lg p-3 outline-hidden focus-visible:ring-2 focus-visible:ring-ring motion-safe:transition-colors',
          list ? 'items-center' : 'flex-col',
        )}
      >
        <div
          className={cn(
            'overflow-hidden rounded-md bg-muted/40 p-2',
            list ? 'h-14 w-28 shrink-0' : 'h-24 w-full',
          )}
        >
          {graph && summary && summary.total > 0 ? (
            <MiniMap graph={graph} label={t('wall.mapLabel')} />
          ) : (
            <div
              className="flex h-full items-center justify-center text-muted-foreground"
              aria-busy={topo.isLoading || undefined}
            >
              <FolderGlassIcon aria-hidden="true" className="size-5" />
              {topo.isError ? (
                <span className="ms-2 text-xs">{t('wall.mapError')}</span>
              ) : null}
            </div>
          )}
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <span className="truncate text-sm font-medium">
              <ClipReveal text={project.name} />
              {project.name}
            </span>
            <span className="ms-auto flex shrink-0 items-center gap-1">
              {brands.map((b) => (
                <BrandIcon
                  key={b}
                  name={b}
                  className={cn('size-4', brandSurfaceClass(b))}
                />
              ))}
            </span>
          </div>
          <p className="mt-0.5 flex flex-wrap gap-x-2 text-xs text-muted-foreground">
            <span>
              {summary
                ? t('wall.online', {
                    online: summary.online,
                    total: summary.total,
                  })
                : t('wall.loading')}
            </span>
            <span>
              {facts?.last_deploy_at
                ? t('wall.lastDeploy', {
                    when: formatRelativeTime(facts.last_deploy_at),
                  })
                : t('wall.noDeploys')}
            </span>
            {envs.length > 0 ? <span>{envs.join(', ')}</span> : null}
          </p>
        </div>
      </Link>
      {appNames.length > 0 ? (
        <ProjectCardChanges apps={appNames} enabled={seen} />
      ) : null}
      <div className="flex items-center gap-2 px-3">
        <div className="min-w-0 flex-1">
          <ProjectGroupFolders groups={groups} />
        </div>
        <ProjectGroupsDialog
          projectId={project.id}
          projectName={project.name}
        />
      </div>
    </div>
  )
}

// ref: 4dc6ea5c6d90
