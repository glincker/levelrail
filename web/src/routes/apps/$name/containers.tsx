import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { AppContainersPanel } from '../../../components/apps/AppContainersPanel'
import { RestartInstanceButton } from '../../../components/RestartInstanceButton'
import { replicaIndexOf } from '../../../queries/appContainers'

// Per-replica container details; route code splitting keeps it out of the first load.
export const Route = createFileRoute('/apps/$name/containers')({
  component: ContainersSection,
})

const ACTION =
  'rounded-sm text-[13px] underline underline-offset-4 outline-none focus-visible:ring-2 focus-visible:ring-ring'

function ContainersSection() {
  const { name } = Route.useParams()
  const { t } = useTranslation('appContainers')
  const { t: tShell } = useTranslation('uiShared')
  return (
    <AppContainersPanel
      name={name}
      renderActions={(c) => (
        <span className="inline-flex gap-3">
          {c.state === 'running' ? (
            <Link
              to="/apps/$name/exec"
              params={{ name }}
              search={{ replica: replicaIndexOf(c.name) }}
              aria-label={tShell('replicaPicker.shellFor', {
                container: c.name,
              })}
              className={ACTION}
            >
              {tShell('replicaPicker.shell')}
            </Link>
          ) : null}
          <Link
            to="/apps/$name/logs"
            params={{ name }}
            search={{ tab: 'search', container: c.id }}
            aria-label={t('logsFor', { container: c.name })}
            className={ACTION}
          >
            {t('logs')}
          </Link>
          {c.state === 'running' ? (
            <RestartInstanceButton
              appName={name}
              containerId={c.id}
              containerName={c.name}
            />
          ) : null}
        </span>
      )}
    />
  )
}
