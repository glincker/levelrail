import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { PackageGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { CreateResourceWizard } from '../../components/CreateResourceWizard'
import { TemplateMarketplace } from '../../components/TemplateMarketplace'
import { PageBanner } from '../../components/PageBanner'
import { LazyTemplatesDiagram } from '../../components/banners/LazyDiagrams'
import { Button } from '@/components/ui/button'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { TemplateDeployPrefill } from '../../components/templates/TemplateDeployPrefill'
import { TemplateDeployResult } from '../../components/templates/TemplateDeployResult'
import { CreateProjectSelect } from '../../components/projects/CreateProjectSelect'
import {
  parseFilterSearch,
  stateFromSearch,
  stateToSearch,
  type TemplateFilterSearch,
} from '../../lib/templateFilterParams'
import { TemplateNameDialog } from '../../components/templates/TemplateNameDialog'
import { useNamedTemplateDeploy } from '../../hooks/useDeployTemplateNow'

const TemplateUpgradeFleetCard = lazy(
  () => import('../../components/templates/TemplateUpgradeFleetCard'),
)
const TemplateSourcesLink = lazy(
  () => import('../../components/templates/sources/TemplateSourcesLink'),
)

// Standalone, shareable "what's in the catalog" page, separate from the
// in-wizard picker BrowseTemplatesFields owns: this route has no dialog
// to sit inside, so it's the natural landing target for a template
// card's name/logo link and for sharing the catalog itself outside the
// app (no auth-walled dialog to open first). This page gets the full
// browse/discover treatment (category rail, search, virtualized grid)
// via TemplateMarketplace; the in-wizard step keeps the compact
// ServiceTemplateGrid it already had, since a dialog has no room for a
// sidebar. Only the select/deploy callbacks differ per caller.
export const Route = createFileRoute('/templates/')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { deploy?: string } & TemplateFilterSearch => ({
    ...parseFilterSearch(search),
    deploy:
      typeof search.deploy === 'string' && search.deploy.trim() !== ''
        ? search.deploy.trim()
        : undefined,
  }),
  component: TemplatesPage,
})

function TemplatesPage() {
  const { t } = useTranslation('templates')
  const navigate = useNavigate()
  const { deploy, ...filterSearch } = Route.useSearch()
  const [initialFilters] = useState(() => stateFromSearch(filterSearch))
  const [projectId, setProjectId] = useState<string>()
  const namedDeploy = useNamedTemplateDeploy(projectId)
  const newFromTemplate = (
    <CreateResourceWizard
      initialSelected="browse-templates"
      trigger={
        <Button size="sm" variant="outline">
          <PlusGlassIcon size="1.4em" />
          {t('page.new')}
        </Button>
      }
    />
  )

  if (deploy) return <TemplateDeployPrefill slug={deploy} />

  return (
    <PageTemplate
      title={t('page.title')}
      description={t('page.description')}
      banner={
        <PageBanner
          icon={<PackageGlassIcon size="1.4em" />}
          titleKey="templates:page.title"
          descriptionKey="templates:banner.description"
          action={
            <div className="flex flex-wrap items-center gap-2">
              {newFromTemplate}
              <Suspense fallback={null}>
                <TemplateSourcesLink />
              </Suspense>
            </div>
          }
          illustration={<LazyTemplatesDiagram size="compact" />}
          size="compact"
        />
      }
    >
      <Suspense fallback={null}>
        <TemplateUpgradeFleetCard />
      </Suspense>
      <TemplateMarketplace
        projectId={projectId}
        onProjectChange={setProjectId}
        initialFilters={initialFilters}
        onFiltersChange={(state) => {
          void navigate({
            to: '/templates',
            search: { ...stateToSearch(state), deploy },
            replace: true,
          })
        }}
        onSelect={(id) => {
          void navigate({ to: '/templates/$id', params: { id } })
        }}
        toolbarExtra={
          <CreateProjectSelect
            id="templates-project"
            value={projectId}
            onChange={setProjectId}
          />
        }
        onDeployNow={(template) => {
          // Required settings need the form first, not a blind deploy.
          if (template.requires_configuration) {
            void navigate({
              to: '/templates/$id',
              params: { id: template.id },
              hash: 'template-deploy',
            })
            return
          }
          namedDeploy.ask(template)
        }}
        deployingId={namedDeploy.pendingId}
        emptyAction={newFromTemplate}
      />
      <TemplateNameDialog deploy={namedDeploy} />
      <TemplateDeployResult
        result={namedDeploy.deployed?.response ?? null}
        templateId={namedDeploy.deployed?.templateId}
        onClose={namedDeploy.clearDeployed}
      />
    </PageTemplate>
  )
}
