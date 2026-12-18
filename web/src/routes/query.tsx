import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { SearchGlassIcon } from '@thesvg/ui-react'
import { QuerySurface } from '@/components/query/QuerySurface'
import { PageTemplate } from '@/components/shell/PageTemplate'

export const Route = createFileRoute('/query')({
  component: QueryPage,
})

function QueryPage() {
  const { t } = useTranslation('query')
  return (
    <PageTemplate
      title={t('title')}
      description={t('description')}
      icon={<SearchGlassIcon size="1.4em" />}
    >
      <QuerySurface />
    </PageTemplate>
  )
}

// ref: dc06bd55e4cb
