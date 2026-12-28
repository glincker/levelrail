import { createFileRoute } from '@tanstack/react-router'
import { lazy, Suspense } from 'react'
import { SavedCommandsCard } from '../../../components/apps/SavedCommandsCard'
import { ScheduledTasksPanel } from '../../../components/ScheduledTasksPanel'

// Real deep-linkable nested route, matching alerts.tsx/domains.tsx's own
// shape: routes/apps/$name.tsx's layout owns the loader/header, this
// file only renders the section itself. No shared query-cache read
// needed here beyond appName.
const JobHealthCard = lazy(
  () => import('../../../components/jobs/JobHealthCard'),
)

export const Route = createFileRoute('/apps/$name/scheduled-tasks')({
  component: ScheduledTasksSection,
})

function ScheduledTasksSection() {
  const { name } = Route.useParams()
  return (
    <div className="space-y-4">
      <Suspense fallback={null}>
        <JobHealthCard appName={name} />
      </Suspense>
      <ScheduledTasksPanel appName={name} />
      <SavedCommandsCard appName={name} />
    </div>
  )
}
