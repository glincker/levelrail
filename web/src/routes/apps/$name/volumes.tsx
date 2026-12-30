import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useApp } from '../../../queries/apps'
import { AppVolumesEditor } from '../../../components/AppVolumesEditor'
import { AppVolumeBackupsSection } from '../../../components/AppVolumeBackupsSection'
import { SqliteMoveCard } from '../../../components/databases/SqliteMoveDialog'
import { AppVolumeFilesSection } from '../../../components/AppVolumeFilesSection'
import { AppVolumeGrowSection } from '../../../components/AppVolumeGrowSection'
import { AppShareMountsSection } from '../../../components/AppShareMountsSection'
import { AppBindMountsSection } from '../../../components/AppBindMountsSection'

const ComposeDbBackupsCard = lazy(() =>
  import('../../../components/ComposeDbBackupsCard').then((m) => ({
    default: m.ComposeDbBackupsCard,
  })),
)

const UnsavedDataCard = lazy(
  () => import('../../../components/unsavedData/UnsavedDataCard'),
)
const InterruptedWorkPanel = lazy(
  () => import('../../../components/interruptedWork/InterruptedWorkPanel'),
)

// Real deep-linkable route for an app's named Docker volumes: attach/
// detach (AppVolumesEditor, PUT /api/v1/apps/{name}/volumes) plus the
// existing backup history, manual trigger, restore, and schedule,
// mirroring routes/databases/$name/overview.tsx's own backups section
// for the database resource kind. Reads app data from the query cache
// the parent layout route's loader already primed (queries/apps.ts), no
// fetch of its own. AppBindMountsSection renders nothing when the app
// has no bind mounts, so this stays byte-identical to before that
// feature existed for every app that doesn't use it.
export const Route = createFileRoute('/apps/$name/volumes')({
  // Optional: preselects the volume in the files and growth sections.
  // mount: a path that prefills the add form without attaching anything.
  validateSearch: (
    search: Record<string, unknown>,
  ): { volume?: string; mount?: string } => ({
    ...(typeof search.volume === 'string' ? { volume: search.volume } : {}),
    ...(typeof search.mount === 'string' ? { mount: search.mount } : {}),
  }),
  component: VolumesSection,
})

function VolumesSection() {
  const { name } = Route.useParams()
  const { volume, mount } = Route.useSearch()
  const { data: app } = useApp(name)

  return (
    <div className="space-y-6">
      <Suspense fallback={null}>
        <InterruptedWorkPanel appName={name} />
        <UnsavedDataCard appName={name} />
      </Suspense>
      <AppVolumesEditor
        key={`editor-${mount ?? ''}`}
        appName={name}
        volumes={app.volumes}
        initialPath={mount}
      />
      <div id="volume-backups" className="scroll-mt-24">
        <AppVolumeBackupsSection
          key={`backups-${volume ?? ''}`}
          appName={name}
          volumes={app.volumes}
          initialVolume={volume}
        />
      </div>
      <SqliteMoveCard
        app={name}
        volumes={(app.volumes ?? []).map((v) => v.name)}
      />
      <Suspense fallback={null}>
        <ComposeDbBackupsCard appName={name} />
      </Suspense>
      <div id="volume-files" className="scroll-mt-24">
        <AppVolumeFilesSection
          key={`files-${volume ?? ''}`}
          appName={name}
          volumes={app.volumes}
          initialVolume={volume}
        />
      </div>
      <div id="volume-grow" className="scroll-mt-24">
        <AppVolumeGrowSection
          key={`grow-${volume ?? ''}`}
          appName={name}
          volumes={app.volumes}
          initialVolume={volume}
        />
      </div>
      <AppShareMountsSection appName={name} />
      <AppBindMountsSection bindMounts={app.bind_mounts} />
    </div>
  )
}
