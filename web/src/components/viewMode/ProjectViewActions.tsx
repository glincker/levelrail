import { useNavigate } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { DeleteProjectDialog } from '../DeleteProjectDialog'
import { CloneProjectDialog } from '../projects/CloneProjectDialog'
import { ExportProjectDialog } from '../projects/ExportProjectDialog'
import { PauseResumeProjectButton } from '../PauseResumeProjectButton'
import { RestartProjectButton } from '../RestartProjectButton'
import { forgetViewedProject } from '../../lib/createProject'
import { appListQueryOptions } from '../../queries/apps'
import { databaseListQueryOptions } from '../../queries/databases'

// Same project actions in both views, so neither mode has a feature the other lacks.
export function ProjectViewActions({
  projectId,
  projectName,
}: {
  projectId: string
  projectName: string
}) {
  const navigate = useNavigate()
  const { data: apps } = useSuspenseQuery(appListQueryOptions())
  const { data: databases } = useSuspenseQuery(databaseListQueryOptions())
  const projectApps = apps.filter((a) => a.project_id === projectId)
  const hasDatabases = databases.some((d) => d.project_id === projectId)
  return (
    <>
      {projectApps.length === 0 && !hasDatabases ? null : (
        <PauseResumeProjectButton id={projectId} name={projectName} />
      )}
      <CloneProjectDialog projectId={projectId} projectName={projectName} />
      <ExportProjectDialog
        projectId={projectId}
        projectName={projectName}
        appNames={projectApps.map((a) => a.name)}
      />
      <RestartProjectButton
        id={projectId}
        disabled={projectApps.length === 0}
      />
      <DeleteProjectDialog
        id={projectId}
        name={projectName}
        onDeleted={() => {
          forgetViewedProject(projectId)
          void navigate({ to: '/projects' })
        }}
      />
    </>
  )
}

// ref: 8f671dfecd82
