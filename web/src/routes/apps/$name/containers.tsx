import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { AppContainersPanel } from '../../../components/apps/AppContainersPanel'

// Per-replica container details; route code splitting keeps it out of the first load.
export const Route = createFileRoute('/apps/$name/containers')({
  component: ContainersSection,
})

function ContainersSection() {
  const { name } = Route.useParams()
  const { t } = useTranslation('appContainers')
  return (
    <AppContainersPanel
      name={name}
      renderActions={(c) => (
        <Link
          to="/apps/$name/logs"
          params={{ name }}
          search={{ tab: 'search', container: c.id }}
          aria-label={t('logsFor', { container: c.name })}
          className="rounded-sm text-[13px] underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring"
        >
          {t('logs')}
        </Link>
      )}
    />
  )
}
