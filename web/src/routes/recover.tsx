import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { RecoveryPage } from '@/components/outageRecovery/RecoveryPage'
import { parseSearch } from '../lib/outageRecoverySearch'

// Reruns what failed during an outage, one item at a time.
export const Route = createFileRoute('/recover')({
  validateSearch: parseSearch,
  component: RecoverRoute,
})

function RecoverRoute() {
  const search = Route.useSearch()
  const navigate = useNavigate({ from: Route.fullPath })
  return (
    <RecoveryPage
      search={search}
      onSearch={(next) => void navigate({ search: next })}
    />
  )
}

// ref: d8edf951d361
