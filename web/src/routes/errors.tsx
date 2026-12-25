import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PageHeader } from '@/components/shell/PageHeader'
import { ErrorsFleetView } from '../components/errorsFleet/ErrorsFleetView'
import { parseErrorsFleetSearch } from '../lib/errorsFleetSearch'

export const Route = createFileRoute('/errors')({
  validateSearch: parseErrorsFleetSearch,
  component: ErrorsPage,
})

function ErrorsPage() {
  const { t } = useTranslation('errorsFleet')
  const search = Route.useSearch()
  const navigate = useNavigate({ from: '/errors' })
  return (
    <div className="space-y-6">
      <PageHeader title={t('title')} description={t('description')} />
      <ErrorsFleetView
        search={search}
        onSearch={(next) => {
          void navigate({ search: next, replace: true })
        }}
      />
    </div>
  )
}

// ref: 4011dd919512
