import { createFileRoute } from '@tanstack/react-router'
import { NasPage } from '../components/nas/NasPage'
import { TrueNasCard } from '../components/nas/TrueNasCard'
import { UnraidCard } from '../components/homelab/UnraidCard'

// The host lives in the URL so one NAS's view can be linked.
export const Route = createFileRoute('/storage_/nas')({
  validateSearch: (search: Record<string, unknown>): { host?: string } =>
    typeof search.host === 'string' ? { host: search.host } : {},
  component: NasRoute,
})

function NasRoute() {
  const { host } = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <div className="flex flex-col gap-(--glinr-page-gap)">
      <NasPage
        host={host}
        onSelect={(next) => {
          void navigate({ search: { host: next }, replace: true })
        }}
      />
      <TrueNasCard />
      <UnraidCard />
    </div>
  )
}
