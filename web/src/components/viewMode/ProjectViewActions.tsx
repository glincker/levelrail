import { useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useNavigate } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import {
  CopyGlassIcon,
  DownloadGlassIcon,
  EllipsisGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { DeleteProjectDialog } from '../DeleteProjectDialog'
import { CloneProjectDialog } from '../projects/CloneProjectDialog'
import { ExportProjectDialog } from '../projects/ExportProjectDialog'
import { PauseResumeProjectButton } from '../PauseResumeProjectButton'
import { RestartProjectButton } from '../RestartProjectButton'
import { forgetViewedProject } from '../../lib/createProject'
import { appListQueryOptions } from '../../queries/apps'
import { databaseListQueryOptions } from '../../queries/databases'

// Same project actions in both views. Stop, start and restart stay inline; the rest sit in one overflow menu.
export function ProjectViewActions({
  projectId,
  projectName,
}: {
  projectId: string
  projectName: string
}) {
  const navigate = useNavigate()
  const t = useUntypedNamespaceT('projectClone')
  const tExport = useUntypedNamespaceT('projectExport')
  const [dialog, setDialog] = useState<'clone' | 'export' | 'delete' | null>(
    null,
  )
  const { data: apps } = useSuspenseQuery(appListQueryOptions())
  const { data: databases } = useSuspenseQuery(databaseListQueryOptions())
  const projectApps = apps.filter((a) => a.project_id === projectId)
  const hasDatabases = databases.some((d) => d.project_id === projectId)
  return (
    <>
      {projectApps.length === 0 && !hasDatabases ? null : (
        <PauseResumeProjectButton id={projectId} name={projectName} />
      )}
      <RestartProjectButton
        id={projectId}
        disabled={projectApps.length === 0}
      />
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={t('moreActions')}
          className="inline-flex size-8 items-center justify-center rounded-md border border-border text-muted-foreground hover:bg-foreground/10 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        >
          <EllipsisGlassIcon className="size-5" aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onClick={() => setDialog('clone')}>
            <CopyGlassIcon className="size-5" aria-hidden="true" />
            {t('trigger')}
          </DropdownMenuItem>
          <DropdownMenuItem
            disabled={projectApps.length === 0}
            onClick={() => setDialog('export')}
          >
            <DownloadGlassIcon className="size-5" aria-hidden="true" />
            {tExport('trigger')}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem
            className="text-destructive"
            onClick={() => setDialog('delete')}
          >
            <TrashGlassIcon className="size-5" aria-hidden="true" />
            {t('deleteAction')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <CloneProjectDialog
        projectId={projectId}
        projectName={projectName}
        open={dialog === 'clone'}
        onOpenChange={(o) => {
          if (!o) setDialog(null)
        }}
      />
      <ExportProjectDialog
        projectId={projectId}
        projectName={projectName}
        appNames={projectApps.map((a) => a.name)}
        open={dialog === 'export'}
        onOpenChange={(o) => {
          if (!o) setDialog(null)
        }}
      />
      <DeleteProjectDialog
        id={projectId}
        name={projectName}
        open={dialog === 'delete'}
        onOpenChange={(o) => {
          if (!o) setDialog(null)
        }}
        onDeleted={() => {
          forgetViewedProject(projectId)
          void navigate({ to: '/projects' })
        }}
      />
    </>
  )
}

// ref: 8f671dfecd82
