import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PageHeader } from '@/components/shell/PageHeader'
import { InboxView } from '../components/inbox/InboxView'

interface InboxSearch {
  app?: string
}

// Resource names are short slugs, optionally "database:<name>"; anything else is ignored.
const APP_PARAM = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/

export function parseInboxSearch(search: Record<string, unknown>): InboxSearch {
  const app = typeof search.app === 'string' ? search.app : ''
  return APP_PARAM.test(app) ? { app } : {}
}

export const Route = createFileRoute('/inbox')({
  validateSearch: parseInboxSearch,
  component: InboxPage,
})

function InboxPage() {
  const { t } = useTranslation('inbox')
  const { app } = Route.useSearch()
  const navigate = useNavigate({ from: '/inbox' })
  return (
    <div className="space-y-6">
      <PageHeader title={t('page.title')} description={t('page.description')} />
      <InboxView
        app={app}
        onClearApp={() => {
          void navigate({ search: {} })
        }}
      />
    </div>
  )
}
