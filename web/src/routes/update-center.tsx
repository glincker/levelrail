import { createFileRoute } from '@tanstack/react-router'
import { UpdateCenterPage } from '../components/updateCenter/UpdateCenterPage'
import { parseUpdateCenterSearch } from '../components/updateCenter/filters'

export const Route = createFileRoute('/update-center')({
  validateSearch: parseUpdateCenterSearch,
  component: UpdateCenterRoute,
})

function UpdateCenterRoute() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <UpdateCenterPage
      search={search}
      onSearchChange={(next) => {
        void navigate({ search: next, replace: true })
      }}
    />
  )
}

// ref: 74c5812fe49f
