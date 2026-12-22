import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import {
  CopyGlassIcon,
  EllipsisGlassIcon,
  FolderGlassIcon,
  MapGlassIcon,
  PinGlassIcon,
  PinGlassOutlineIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { buttonVariants } from '@/components/ui/button'
import { InlineEdit } from '@/components/ui/inline-edit'
import { RESOURCE_CARD_LINK } from '@/components/ui/resource-card'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useAbilities } from '@/hooks/useAbilities'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { formatRelativeTime } from '../../lib/relativeTime'
import { brandSurfaceClass, engineBrand } from '../../lib/engineBrand'
import { useProjectGroups } from '../../queries/projectGroups'
import { useRenameProject } from '../../queries/projects'
import type { ProjectResource } from '../../types/projectDetail'
import { BrandIcon } from '../BrandIcon'
import { DeleteProjectDialog } from '../DeleteProjectDialog'
import { CloneProjectDialog } from '../projects/CloneProjectDialog'
import { ProjectHealthLine } from '../projects/ProjectHealth'
import { ProjectGroupFolders } from '../projectGroups/ProjectGroupFolders'
import { ProjectGroupsDialog } from '../projectGroups/ProjectGroupsDialog'
import { dayBuckets, healthOf, type BoardData } from './boardData'
import { DeployActivity } from './DeployActivity'
import { MiniMap } from './MiniMap'
import { ProjectPlacement } from './ProjectPlacement'
import { useInViewOnce } from './useInViewOnce'
import { summarize, useWallTopology } from './wallTopology'

const MAX_LOGOS = 3

function dotFor(total: number, online: number, failing: number) {
  if (failing > 0) return 'bg-tone-danger-solid'
  if (total > 0 && online === total) return 'bg-tone-success-solid'
  return 'bg-tone-neutral-solid'
}

export function ProjectWallCard({
  project,
  list,
  showMap,
  data,
  pinned,
  onTogglePin,
  canvas,
}: {
  project: ProjectResource
  list: boolean
  showMap: boolean
  data: BoardData
  pinned: boolean
  onTogglePin: (id: string) => void
  canvas: boolean
}) {
  const t = useUntypedNamespaceT('canvas')
  const tc = useUntypedNamespaceT('common')
  const { can } = useAbilities()
  const canWrite = can('write')
  const rename = useRenameProject()
  const [dialog, setDialog] = useState<'clone' | 'delete' | null>(null)
  const { ref, seen } = useInViewOnce<HTMLDivElement>()
  const topo = useWallTopology(project.id, seen && showMap)
  const groups = useProjectGroups(project.id, seen).data ?? []

  const apps = data.apps.filter((a) => a.project_id === project.id)
  const dbs = data.databases.filter((d) => d.project_id === project.id)
  const health = healthOf([...apps, ...dbs])
  const mine = data.deploys.filter(
    (d) => data.projectByApp.get(d.app) === project.id,
  )
  const lastDeploy = mine[0]?.started_at ?? project.summary?.last_deploy_at
  const engines = useMemo(
    () => new Map(data.databases.map((d) => [d.name, d.engine])),
    [data.databases],
  )
  const brands = [
    ...new Set(
      (project.summary?.stack ?? [])
        .map((k) => engineBrand(k))
        .filter((b): b is NonNullable<typeof b> => b !== null),
    ),
  ].slice(0, MAX_LOGOS)
  const envs = project.summary?.environments ?? []
  const graph = topo.data
  const drawable = graph && summarize(graph).total > 0
  const PinIcon = pinned ? PinGlassIcon : PinGlassOutlineIcon
  const mapTarget = canvas
    ? ({
        to: '/projects/$id',
        params: { id: project.id },
        search: { view: 'canvas' },
      } as const)
    : ({
        to: '/projects/$id/topology',
        params: { id: project.id },
      } as const)

  return (
    <div
      ref={ref}
      className={cn(
        'relative flex h-full min-w-0 gap-3 rounded-xl border border-border bg-card p-3 shadow-sm hover:border-state-selected-border hover:shadow-md motion-safe:transition-shadow',
        list ? 'flex-col @3xl:flex-row @3xl:items-center' : 'flex-col',
      )}
    >
      {showMap ? (
        <div
          aria-busy={topo.isLoading || undefined}
          className={cn(
            'overflow-hidden rounded-lg border border-border/60 bg-linear-to-br from-tone-accent-soft to-muted/40',
            list ? 'h-20 w-full shrink-0 @3xl:w-44' : 'h-36 w-full',
          )}
        >
          {drawable ? (
            <MiniMap
              graph={graph}
              engines={engines}
              label={t('wall.mapLabel')}
            />
          ) : (
            <div className="flex h-full items-center justify-center gap-2 text-xs text-muted-foreground">
              <FolderGlassIcon aria-hidden="true" className="size-5" />
              {topo.isError
                ? t('wall.mapError')
                : graph
                  ? t('board.mapEmpty')
                  : null}
            </div>
          )}
        </div>
      ) : null}
      <div className="min-w-0 flex-1 space-y-2">
        <div className="flex min-w-0 items-center gap-2">
          <span
            aria-hidden="true"
            className={cn(
              'size-2.5 shrink-0 rounded-full',
              dotFor(health.total, health.online, health.failing),
            )}
          />
          {canWrite ? (
            <span className="flex min-w-0 items-center">
              <InlineEdit
                value={project.name}
                label={tc('projectsPage.card.rename', { name: project.name })}
                className="relative z-10 font-semibold"
                onSave={async (name) => {
                  await rename.mutateAsync({ id: project.id, name })
                }}
              />
              <Link
                to="/projects/$id"
                params={{ id: project.id }}
                className={RESOURCE_CARD_LINK}
                aria-label={project.name}
              />
            </span>
          ) : (
            <Link
              to="/projects/$id"
              params={{ id: project.id }}
              className={cn(RESOURCE_CARD_LINK, 'min-w-0 font-semibold')}
            >
              <TruncatedText text={project.name} />
            </Link>
          )}
          {pinned ? (
            <PinGlassIcon
              className="size-4 shrink-0 text-muted-foreground"
              aria-label={tc('projectsPage.card.pinned')}
            />
          ) : null}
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
        <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
          {data.ready ? (
            <span>
              {t('wall.online', {
                online: health.online,
                total: health.total,
              })}
            </span>
          ) : null}
          <span>
            {lastDeploy
              ? t('wall.lastDeploy', { when: formatRelativeTime(lastDeploy) })
              : t('wall.noDeploys')}
          </span>
          {envs.length > 0 ? <span>{envs.join(', ')}</span> : null}
          {health.failing > 0 ? (
            <ProjectHealthLine projectId={project.id} />
          ) : null}
        </div>
        <ProjectPlacement projectId={project.id} data={data} />
        <ProjectGroupFolders groups={groups} />
      </div>
      {data.deploysReady ? (
        <div className={cn(list && 'w-full shrink-0 @3xl:w-40')}>
          <DeployActivity days={dayBuckets(mine, data.now, data.since)} />
        </div>
      ) : null}
      <div className="relative z-10 flex items-center gap-1">
        <Link
          {...mapTarget}
          className={cn(buttonVariants({ variant: 'outline', size: 'sm' }))}
        >
          <MapGlassIcon className="size-4" aria-hidden="true" />
          {t('board.openMap')}
        </Link>
        <span className="ms-auto flex items-center gap-1">
          <ProjectGroupsDialog
            projectId={project.id}
            projectName={project.name}
          />
          <DropdownMenu>
            <DropdownMenuTrigger
              aria-label={tc('projectsPage.card.actions', {
                name: project.name,
              })}
              className="inline-flex size-8 items-center justify-center rounded-md text-muted-foreground hover:bg-foreground/10 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              <EllipsisGlassIcon className="size-5" aria-hidden="true" />
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuItem onClick={() => onTogglePin(project.id)}>
                <PinIcon className="size-5" aria-hidden="true" />
                {tc(
                  pinned ? 'projectsPage.list.unpin' : 'projectsPage.list.pin',
                  { name: project.name },
                )}
              </DropdownMenuItem>
              {canWrite ? (
                <>
                  <DropdownMenuItem onClick={() => setDialog('clone')}>
                    <CopyGlassIcon className="size-5" aria-hidden="true" />
                    {tc('projectsPage.card.clone')}
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    className="text-destructive"
                    onClick={() => setDialog('delete')}
                  >
                    <TrashGlassIcon className="size-5" aria-hidden="true" />
                    {tc('projectsPage.card.delete')}
                  </DropdownMenuItem>
                </>
              ) : null}
            </DropdownMenuContent>
          </DropdownMenu>
        </span>
      </div>
      {dialog === 'clone' ? (
        <CloneProjectDialog
          projectId={project.id}
          projectName={project.name}
          open
          onOpenChange={(o) => {
            if (!o) setDialog(null)
          }}
        />
      ) : null}
      {dialog === 'delete' ? (
        <DeleteProjectDialog
          id={project.id}
          name={project.name}
          open
          onOpenChange={(o) => {
            if (!o) setDialog(null)
          }}
        />
      ) : null}
    </div>
  )
}

// ref: 4dc6ea5c6d90
