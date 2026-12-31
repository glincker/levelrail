import { useQuery } from '@tanstack/react-query'
import { Link, createFileRoute, useNavigate } from '@tanstack/react-router'
import {
  organizationDetailQueryOptions,
  useOrganization,
} from '../../queries/organizations'
import { organizationEnvQueryOptions } from '../../queries/organizationEnv'
import { projectListQueryOptions, useProjects } from '../../queries/projects'
import { PROJECT_LIST_GRID, RowSkeleton } from '../../components/ProjectRow'
import { OrgHome } from '../../components/organizations/OrgHome'
import { teamListQueryOptions } from '../../queries/teams'
import { useIsRoot } from '../../hooks/useIsRoot'
import { OrgEditProfile } from '../../components/organizations/OrgEditProfile'
import {
  OrgDangerSection,
  OrgMembersCard,
  OrgProjectsSection,
  OrgVariablesSection,
} from '../../components/organizations/OrgSections'
import { orgAccess } from '@/lib/orgAccess'
import { resolveAccent } from '@/lib/orgPresets'
import { PageToc, type TocItem } from '../../components/PageToc'
import { useTranslation } from 'react-i18next'
import { Breadcrumbs } from '../../components/Breadcrumbs'
import { routeErrorMessage } from '../../lib/apiError'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { PageHeader } from '@/components/shell/PageHeader'

// Organization detail route: the org's own name plus every project
// currently filed under it, the sibling-navigation surface an operator
// needs once they're looking at one org among several, mirroring
// routes/projects/$id.tsx's own "filter the shared list client-side"
// shape for apps/databases (internal/api/organizations.go has no
// server-side filtered endpoint either).
export const Route = createFileRoute('/organizations/$id')({
  loader: ({ context: { queryClient }, params: { id } }) =>
    Promise.all([
      queryClient.ensureQueryData(organizationDetailQueryOptions(id)),
      queryClient.ensureQueryData(projectListQueryOptions()),
      queryClient.ensureQueryData(organizationEnvQueryOptions(id)),
    ]),
  component: OrganizationDetailPage,
  pendingComponent: OrganizationDetailPending,
  errorComponent: OrganizationDetailError,
})

function OrganizationDetailPage() {
  const { id } = Route.useParams()
  const navigate = useNavigate()
  const { data: organization } = useOrganization(id)
  const { data: projects } = useProjects()
  const orgProjects = projects.filter((p) => p.org_id === id)
  const root = useIsRoot()
  const { data: teams } = useQuery(teamListQueryOptions())
  const team = teams?.find((tm) => tm.id === id)
  const isDefault = team?.default === true
  const access = orgAccess(team?.role, root, isDefault)
  const canManage = access.canEdit && (root || !isDefault)
  const { t } = useTranslation('settings')
  const toc: TocItem[] = [
    { id: 'org-overview', label: t('organizationToc.overview') },
    { id: 'org-projects', label: t('organizationToc.projects') },
    ...(access.canSeeVariables
      ? [{ id: 'org-variables', label: t('organizationToc.variables') }]
      : []),
    ...(access.canDelete
      ? [{ id: 'org-danger', label: t('organizationToc.danger') }]
      : []),
  ]

  return (
    <div
      className="space-y-6"
      data-org-accent={resolveAccent(organization.accent)}
    >
      <PageHeader
        breadcrumb={<Breadcrumbs organizationId={id} />}
        title={organization.name}
      />
      <div className="grid items-start gap-8 xl:grid-cols-[minmax(0,1fr)_12rem]">
        <div className="min-w-0 space-y-8 pb-6">
          <section id="org-overview" className="scroll-mt-20 space-y-3">
            <OrgHome
              organization={organization}
              actions={
                canManage ? (
                  <OrgEditProfile
                    organization={organization}
                    isDefault={isDefault}
                  />
                ) : undefined
              }
            />
            <OrgMembersCard orgId={id} canManage={access.canManageMembers} />
          </section>
          <OrgProjectsSection
            orgId={id}
            projects={orgProjects}
            access={access}
          />
          <OrgVariablesSection orgId={id} access={access} />
          <OrgDangerSection
            organization={organization}
            isDefault={isDefault}
            access={access}
            projectCount={orgProjects.length}
            onDeleted={() => {
              void navigate({ to: '/settings/organizations' })
            }}
          />
        </div>
        <PageToc
          items={toc}
          variant="list"
          title={t('organizationToc.title')}
        />
      </div>
    </div>
  )
}

// Route-level fallback for the loader's pending phase: the organization's
// own name isn't known yet, so this shows a generic title placeholder
// above RowSkeleton rows for the project list, mirroring
// routes/apps/index.tsx's own pendingComponent shape.
function OrganizationDetailPending() {
  const { t } = useTranslation('settings')
  return (
    <div className="space-y-6">
      <div className="h-6 w-48 animate-pulse motion-reduce:animate-none rounded bg-muted" />
      <div className="overflow-hidden rounded-lg border border-border bg-card">
        <div
          className={`${PROJECT_LIST_GRID} sticky top-0 z-10 border-b border-border bg-card px-4 py-2 text-[13px] font-medium text-muted-foreground`}
        >
          <span aria-hidden="true" />
          <span>{t('orgPage.name')}</span>
          <span>{t('orgPage.created')}</span>
          <span aria-hidden="true" />
        </div>
        {Array.from({ length: 6 }, (_, i) => (
          <RowSkeleton key={i} />
        ))}
      </div>
    </div>
  )
}

function OrganizationDetailError({ error }: { error: unknown }) {
  const { t } = useTranslation('settings')
  return (
    <Alert variant="destructive">
      <AlertDescription>
        <p>{routeErrorMessage(error)}</p>
        <Link
          to="/settings/organizations"
          className="mt-2 inline-block underline"
        >
          {t('orgPage.back')}
        </Link>
      </AlertDescription>
    </Alert>
  )
}
