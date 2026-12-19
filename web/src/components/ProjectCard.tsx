import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CopyGlassIcon,
  EllipsisGlassIcon,
  FolderGlassIcon,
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
import { Card } from '@/components/ui/card'
import { InlineEdit } from '@/components/ui/inline-edit'
import { RESOURCE_CARD_LINK, ResourceCard } from '@/components/ui/resource-card'
import { useAbilities } from '@/hooks/useAbilities'
import { formatRelativeTime } from '@/lib/relativeTime'
import { DeleteProjectDialog } from './DeleteProjectDialog'
import { CloneProjectDialog } from './projects/CloneProjectDialog'
import { ProjectHealthLine } from './projects/ProjectHealth'
import { useRenameProject } from '../queries/projects'
import type { ProjectResource } from '../types/projectDetail'

export function ProjectCard({
  project,
  pinned = false,
  onTogglePin,
}: {
  project: ProjectResource
  pinned?: boolean
  onTogglePin?: (id: string) => void
}) {
  const { t } = useTranslation('common')
  const { can } = useAbilities()
  const [dialog, setDialog] = useState<'clone' | 'delete' | null>(null)
  const PinIcon = pinned ? PinGlassIcon : PinGlassOutlineIcon
  const canWrite = can('write')
  const rename = useRenameProject()
  return (
    <>
      <ResourceCard
        seed={project.id}
        fallbackName={project.name}
        logo={<FolderGlassIcon aria-hidden="true" />}
        title={
          canWrite ? (
            <span className="flex min-w-0 items-center">
              <InlineEdit
                value={project.name}
                label={t('projectsPage.card.rename', { name: project.name })}
                className="relative z-10 font-medium"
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
              className={RESOURCE_CARD_LINK}
            >
              {project.name}
            </Link>
          )
        }
        badges={
          pinned ? (
            <PinGlassIcon
              className="size-4 shrink-0 text-muted-foreground"
              aria-label={t('projectsPage.card.pinned')}
            />
          ) : null
        }
        meta={
          <>
            <time dateTime={project.created_at}>
              {t('projectsPage.card.created', {
                when: formatRelativeTime(project.created_at),
              })}
            </time>
            <ProjectHealthLine projectId={project.id} />
          </>
        }
        menu={
          <DropdownMenu>
            <DropdownMenuTrigger
              aria-label={t('projectsPage.card.actions', {
                name: project.name,
              })}
              className="inline-flex size-8 items-center justify-center rounded-md text-muted-foreground hover:bg-foreground/10 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              <EllipsisGlassIcon className="size-5" aria-hidden="true" />
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              {onTogglePin ? (
                <DropdownMenuItem
                  onClick={() => {
                    onTogglePin(project.id)
                  }}
                >
                  <PinIcon className="size-5" aria-hidden="true" />
                  {t(
                    pinned
                      ? 'projectsPage.list.unpin'
                      : 'projectsPage.list.pin',
                    { name: project.name },
                  )}
                </DropdownMenuItem>
              ) : null}
              {canWrite ? (
                <DropdownMenuItem
                  onClick={() => {
                    setDialog('clone')
                  }}
                >
                  <CopyGlassIcon className="size-5" aria-hidden="true" />
                  {t('projectsPage.card.clone')}
                </DropdownMenuItem>
              ) : null}
              {canWrite ? <DropdownMenuSeparator /> : null}
              {canWrite ? (
                <DropdownMenuItem
                  className="text-destructive"
                  onClick={() => {
                    setDialog('delete')
                  }}
                >
                  <TrashGlassIcon className="size-5" aria-hidden="true" />
                  {t('projectsPage.card.delete')}
                </DropdownMenuItem>
              ) : null}
            </DropdownMenuContent>
          </DropdownMenu>
        }
      />
      {canWrite ? (
        <>
          <CloneProjectDialog
            projectId={project.id}
            projectName={project.name}
            open={dialog === 'clone'}
            onOpenChange={(o) => {
              if (!o) setDialog(null)
            }}
          />
          <DeleteProjectDialog
            id={project.id}
            name={project.name}
            open={dialog === 'delete'}
            onOpenChange={(o) => {
              if (!o) setDialog(null)
            }}
          />
        </>
      ) : null}
    </>
  )
}

/** Loading placeholder with the card's footprint so the grid does not jump. */
export function ProjectCardSkeleton() {
  return (
    <Card
      size="sm"
      aria-hidden="true"
      className="h-full animate-pulse gap-3 motion-reduce:animate-none"
    >
      <div className="-mt-(--card-spacing) h-12 w-full bg-muted" />
      <div className="flex items-start gap-3 px-(--card-spacing)">
        <span className="-mt-9 size-11 shrink-0 rounded-xl bg-muted ring-2 ring-card" />
        <div className="min-w-0 flex-1 space-y-2">
          <div className="h-4 w-2/5 rounded bg-muted" />
          <div className="h-3 w-3/5 rounded bg-muted/60" />
        </div>
      </div>
    </Card>
  )
}
