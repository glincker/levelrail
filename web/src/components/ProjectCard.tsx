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
import { RESOURCE_CARD_LINK, ResourceCard } from '@/components/ui/resource-card'
import { useAbilities } from '@/hooks/useAbilities'
import { formatRelativeTime } from '@/lib/relativeTime'
import { DeleteProjectDialog } from './DeleteProjectDialog'
import { CloneProjectDialog } from './projects/CloneProjectDialog'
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
  return (
    <>
      <ResourceCard
        seed={project.id}
        fallbackName={project.name}
        logo={<FolderGlassIcon aria-hidden="true" />}
        title={
          <Link
            to="/projects/$id"
            params={{ id: project.id }}
            className={RESOURCE_CARD_LINK}
          >
            {project.name}
          </Link>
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
          <time dateTime={project.created_at}>
            {t('projectsPage.card.created', {
              when: formatRelativeTime(project.created_at),
            })}
          </time>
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
    <div
      aria-hidden="true"
      className="h-28 animate-pulse rounded-xl bg-muted motion-reduce:animate-none"
    />
  )
}
