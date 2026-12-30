import { isHeld } from '../../lib/heldAction'
import { PendingApprovalNotice } from '../../components/PendingApprovalNotice'
import { useMemo, useState } from 'react'
import { TemplateDescription } from '@/components/templates/TemplateDescription'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftGlassIcon,
  ExternalLinkGlassIcon,
  RocketGlassIcon,
} from '@thesvg/ui-react'
import {
  serviceTemplateQueryOptions,
  useServiceTemplate,
} from '../../queries/serviceTemplates'
import { useComposePreview } from '../../queries/composeStack'
import { TemplateFacts } from '../../components/templates/TemplateFacts'
import { TemplateRequirementsCard } from '../../components/templates/TemplateRequirementsCard'
import { TemplateStackFile } from '../../components/templates/TemplateStackFile'
import { TemplateFactBadges } from '../../components/templates/TemplateFactBadges'
import { TemplateProofState } from '../../components/templates/TemplateVerifiedBadge'
import { TemplateTrustBadges } from '../../components/templates/TemplateTrustBadges'
import { TemplateServices } from '../../components/templates/TemplateServices'
import { TemplateWhatYouGet } from '../../components/templates/TemplateWhatYouGet'
import { TemplateDeployForm } from '../../components/templates/TemplateDeployForm'
import { TemplateDeployButton } from '../../components/templates/TemplateDeployButton'
import { ManagedDatabaseDeploy } from '../../components/templates/ManagedDatabaseOption'
import { RelatedTemplates } from '../../components/templates/RelatedTemplates'
import { TemplateDeployResult } from '../../components/templates/TemplateDeployResult'
import { CreateProjectSelect } from '../../components/projects/CreateProjectSelect'
import { useDeployTemplateNow } from '../../hooks/useDeployTemplateNow'
import { FavoriteButton } from '../../components/templates/TemplateCard'
import { TemplateLogoTile } from '../../components/TemplateLogoTile'
import { RamFitBadge } from '../../components/RamFitBadge'
import { CreateResourceWizard } from '../../components/CreateResourceWizard'
import {
  appSlug,
  computeTemplateSummary,
  primaryVersion,
} from '../../lib/templateSummary'
import { formatBytes } from '../../lib/format'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { NodeFullHint } from '../../components/NodeFullHint'
import { resourceErrorComponent } from '@/components/resourceErrorComponent'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'

export const Route = createFileRoute('/templates/$id')({
  validateSearch: (search: Record<string, unknown>): { node?: string } =>
    typeof search.node === 'string' && search.node ? { node: search.node } : {},
  loader: ({ context: { queryClient }, params: { id } }) =>
    queryClient.ensureQueryData(serviceTemplateQueryOptions(id)),
  component: TemplateDetailRoute,
  pendingComponent: TemplateDetailSkeleton,
  errorComponent: resourceErrorComponent('template'),
})

function TemplateDetailRoute() {
  const { t } = useTranslation('templates')
  const { id } = Route.useParams()
  const { node } = Route.useSearch()
  const { data: template } = useServiceTemplate(id)
  const [projectId, setProjectId] = useState<string>()
  const deployTemplateNow = useDeployTemplateNow(undefined, {
    projectId,
    showResult: true,
  })
  const preview = useComposePreview(template?.compose ?? '', [])
  const services = useMemo(
    () => (preview.data?.valid ? preview.data.services : []),
    [preview.data],
  )
  const summary = useMemo(
    () =>
      computeTemplateSummary({
        compose: template?.compose ?? '',
        services,
        recommendedMemoryBytes: template?.recommended_memory_bytes,
      }),
    [template, services],
  )

  if (!template) {
    return <TemplateDetailSkeleton />
  }

  const deploying = deployTemplateNow.pendingId === template.id
  const version = primaryVersion(services)
  const images = services.flatMap((s) => (s.image ? [s.image] : []))

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <Link
        to="/templates"
        className="inline-flex items-center gap-1 text-sm text-muted-foreground hover:text-foreground"
      >
        <ArrowLeftGlassIcon className="size-5" aria-hidden="true" />
        {t('detail.back')}
      </Link>

      <header className="flex flex-wrap items-start gap-4 rounded-xl border border-border bg-card p-4 sm:p-5">
        <TemplateLogoTile id={template.id} name={template.name} size="lg" />
        <div className="min-w-0 flex-1 basis-56 space-y-2">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl font-semibold text-foreground">
              {template.name}
            </h1>
            <FavoriteButton template={template} />
            {version ? (
              <Badge variant="muted" className="font-mono">
                {version}
              </Badge>
            ) : null}
            <Badge variant="outline">{template.category}</Badge>
          </div>
          <p className="text-sm text-muted-foreground">{template.slogan}</p>
          <TemplateDescription
            description={template.description}
            slogan={template.slogan}
          />
          <div className="flex flex-wrap items-center gap-2">
            {template.recommended_memory_bytes ? (
              <>
                <Badge variant="muted">
                  {t('detail.ramRecommended', {
                    size: formatBytes(template.recommended_memory_bytes),
                  })}
                </Badge>
                <RamFitBadge
                  recommendedMemoryBytes={template.recommended_memory_bytes}
                />
              </>
            ) : null}
            <TemplateProofState id={template.id} verified={template.verified} />
            <TemplateFactBadges facts={template} full />
            <TemplateTrustBadges images={images} />
            {template.requires_gpu ? (
              <Badge variant="muted">{t('detail.needsGpu')}</Badge>
            ) : null}
            {template.documentation_url ? (
              <a
                href={template.documentation_url}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-1 text-sm text-primary underline underline-offset-4"
              >
                {t('detail.facts.docsLink')}
                <ExternalLinkGlassIcon className="size-5" aria-hidden="true" />
              </a>
            ) : null}
          </div>
        </div>
        <div className="flex flex-col items-start gap-2 sm:items-end">
          {template.manifest ? (
            <Button
              type="button"
              onClick={() => {
                const form = document.getElementById('template-deploy')
                form?.scrollIntoView({ block: 'start' })
                form?.querySelector<HTMLElement>('input, button')?.focus({
                  preventScroll: true,
                })
              }}
            >
              <RocketGlassIcon size="1.4em" aria-hidden="true" />
              {t('detail.deploy.now')}
            </Button>
          ) : template.requires_configuration ? (
            <CreateResourceWizard
              initialSelected="browse-templates"
              initialTemplateId={template.id}
              trigger={
                <Button type="button">
                  <RocketGlassIcon size="1.4em" aria-hidden="true" />
                  {t('detail.deploy.configure')}
                </Button>
              }
            />
          ) : (
            <>
              <Button
                type="button"
                disabled={deploying}
                onClick={() => {
                  deployTemplateNow.deploy(template.id)
                }}
              >
                <RocketGlassIcon size="1.4em" aria-hidden="true" />
                {deploying
                  ? t('detail.deploy.deploying')
                  : t('detail.deploy.now')}
              </Button>
              <CreateProjectSelect
                id="template-project"
                value={projectId}
                onChange={setProjectId}
              />
            </>
          )}
        </div>
      </header>

      {isHeld(deployTemplateNow.error) ? (
        <PendingApprovalNotice />
      ) : deployTemplateNow.isError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {deployTemplateNow.error?.message}
            <NodeFullHint error={deployTemplateNow.error} />
          </AlertDescription>
        </Alert>
      ) : null}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="min-w-0 space-y-6">
          {/* Without parsed services every fact would read as "none". */}
          {services.length > 0 ? (
            <TemplateWhatYouGet
              summary={summary}
              slug={appSlug(template.id, template.name)}
            />
          ) : null}
          <TemplateRequirementsCard requirements={template.requirements} />
          {preview.isPending ? (
            <div role="status" aria-label={t('detail.deployed.loading')}>
              <Skeleton className="h-16 w-full" />
            </div>
          ) : services.length > 0 ? (
            <TemplateServices services={services} />
          ) : null}
          {template.manifest ? (
            <div id="template-deploy" className="scroll-mt-20">
              <TemplateDeployForm
                manifest={template.manifest}
                capabilities={template.requirements.capabilities}
                database={template.managed_database}
                access={template.access}
                mail={template.mail}
                nodeParam={node}
              />
            </div>
          ) : (
            <p className="text-sm text-muted-foreground">
              {template.requires_configuration
                ? t('detail.deploy.configureHint')
                : t('detail.deploy.trial')}
            </p>
          )}
          {!template.manifest &&
          !template.requires_configuration &&
          template.managed_database ? (
            <ManagedDatabaseDeploy
              templateId={template.id}
              database={template.managed_database}
            />
          ) : null}
          <TemplateStackFile
            compose={template.compose}
            slug={appSlug(template.id, template.name)}
          />
          <TemplateDeployButton id={template.id} name={template.name} />
          <RelatedTemplates id={template.id} category={template.category} />
        </div>

        <aside className="space-y-4 lg:sticky lg:top-4 lg:self-start">
          <TemplateFacts
            services={services}
            documentationUrl={template.documentation_url}
            recommendedMemoryBytes={template.recommended_memory_bytes}
          />
        </aside>
      </div>
      <TemplateDeployResult
        result={deployTemplateNow.deployed?.response ?? null}
        templateId={deployTemplateNow.deployed?.templateId}
        onClose={deployTemplateNow.clearDeployed}
      />
    </div>
  )
}

function TemplateDetailSkeleton() {
  return (
    <div className="mx-auto max-w-5xl space-y-6" aria-hidden="true">
      <Skeleton className="h-4 w-32" />
      <div className="flex items-start gap-4 rounded-lg border border-border bg-card p-4">
        <Skeleton className="size-12 shrink-0 rounded-md" />
        <div className="min-w-0 flex-1 space-y-2">
          <div className="flex items-center gap-2">
            <Skeleton className="h-5 w-32" />
            <Skeleton className="h-5 w-16 rounded-full" />
          </div>
          <Skeleton className="h-4 w-56" />
          <Skeleton className="h-4 w-40" />
        </div>
      </div>
      <Skeleton className="h-40 w-full rounded-xl" />
    </div>
  )
}
