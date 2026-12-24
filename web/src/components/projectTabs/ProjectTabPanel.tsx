import { Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { FolderGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useProject } from '../../queries/projects'
import { useOrganizationListOptional } from '../../queries/organizations'
import { useProjectModel } from '../../queries/projectModel'
import { ProjectCreateActions } from '../projects/ProjectCreateActions'
import { LogSearchPanel } from '../LogSearchPanel'
import { MetricsTab } from '../apps/tabs/MetricsTab'
import { MoveToOrganizationDialog } from '../MoveToOrganizationDialog'
import { EmptyState } from '@/components/ui/empty-state'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import type { MetricsSearch } from '../../lib/observabilitySearch'
import { pickPanelApp, type ProjectPanelTab } from './projectTabs'

// Canvas shell project tabs reuse the per app Logs and Metrics views: one app
// at a time, picked from the project's own apps.
export function ProjectTabPanel({
  projectId,
  tab,
}: {
  projectId: string
  tab: ProjectPanelTab
}) {
  const t = useUntypedNamespaceT('canvas')
  const { data: project } = useProject(projectId)
  const { apps } = useProjectModel(projectId)
  const orgs = useOrganizationListOptional()
  const names = apps.map((a) => a.name)
  const [picked, setPicked] = useState('')
  const [metrics, setMetrics] = useState<MetricsSearch>({})
  const app = pickPanelApp(names, picked)
  const needsApp = tab !== 'settings'

  return (
    <section
      className="mx-auto flex w-full max-w-5xl min-w-0 flex-col gap-4 p-4 pb-24 md:p-6"
      aria-label={t(`shell.tabs.${tab}`)}
    >
      <h1 className="text-xl font-semibold">
        {project.name}
        <span className="text-muted-foreground">
          {' '}
          / {t(`shell.tabs.${tab}`)}
        </span>
      </h1>
      {needsApp && names.length > 0 ? (
        <NativeSelect
          aria-label={t('shell.panel.app')}
          value={app}
          onChange={(e) => setPicked(e.target.value)}
          className="w-full sm:w-64"
        >
          {names.map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
        </NativeSelect>
      ) : null}
      {needsApp && names.length === 0 ? (
        <EmptyState
          icon={<FolderGlassIcon className="size-6" />}
          title={t('shell.panel.noApps')}
          description={t('shell.panel.noAppsBody')}
          action={<ProjectCreateActions projectId={projectId} />}
        />
      ) : null}
      <Suspense
        fallback={<Skeleton className="h-48 w-full" aria-hidden="true" />}
      >
        {tab === 'logs' && app ? (
          <LogSearchPanel key={app} appName={app} />
        ) : null}
        {tab === 'observability' && app ? (
          <MetricsTab
            key={app}
            name={app}
            search={metrics}
            onSearchChange={setMetrics}
          />
        ) : null}
      </Suspense>
      {tab === 'settings' ? (
        <div className="flex min-w-0 flex-col gap-4">
          <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
            <span>{t('shell.panel.team')}</span>
            <span className="text-foreground">
              {orgs.data?.find((o) => o.id === project.org_id)?.name ??
                project.org_id ??
                t('shell.panel.noTeam')}
            </span>
            <MoveToOrganizationDialog
              projectId={project.id}
              projectName={project.name}
              currentOrgId={project.org_id}
            />
          </div>
          <h2 className="text-sm font-medium text-muted-foreground">
            {t('shell.panel.appSettings')}
          </h2>
          <ul
            className="flex flex-col gap-1"
            aria-label={t('shell.panel.appSettings')}
          >
            {names.map((n) => (
              <li key={n}>
                <Link
                  to="/apps/$name/deploy-settings"
                  params={{ name: n }}
                  className="flex items-center rounded-md border border-border bg-card px-3 py-2 text-sm outline-hidden hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
                >
                  {n}
                </Link>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </section>
  )
}

// ref: e2767d07abea
