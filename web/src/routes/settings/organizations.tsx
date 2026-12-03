import { createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { UniversityGlassIcon } from '@thesvg/ui-react'
import {
  organizationListQueryOptions,
  useOrganizations,
} from '../../queries/organizations'
import { OrganizationCards } from '../../components/organizations/OrganizationCards'
import { InfoTip } from '../../components/kit'
import { useProjectListOptional } from '../../queries/projects'
import { teamListQueryOptions } from '../../queries/teams'
import { CreateOrganizationDialog } from '../../components/CreateOrganizationDialog'
import { TableSkeleton } from '../../components/ui/table-skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'

// Account-level, mirroring routes/settings/notification-channels.tsx:
// an organization groups projects, assigned from a project's own detail
// page (MoveToOrganizationDialog), the same "connect/create once here,
// attach it elsewhere by id" shape channels and backup targets share.
export const Route = createFileRoute('/settings/organizations')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(organizationListQueryOptions()),
  component: OrganizationsPage,
  pendingComponent: OrganizationsPending,
})

function OrganizationsPage() {
  const { t } = useTranslation('settings')
  const { data: organizations } = useOrganizations()
  const { data: projects } = useProjectListOptional()
  const { data: teams } = useQuery(teamListQueryOptions())
  // Counts come from the cached project list; unknown until it loads.
  const projectCounts = useMemo(() => {
    if (!projects) return undefined
    const counts: Record<string, number> = {}
    for (const p of projects) {
      if (p.org_id) counts[p.org_id] = (counts[p.org_id] ?? 0) + 1
    }
    for (const o of organizations) counts[o.id] ??= 0
    return counts
  }, [projects, organizations])
  const defaultIds = useMemo(
    () => new Set((teams ?? []).filter((tm) => tm.default).map((tm) => tm.id)),
    [teams],
  )

  return (
    <PageTemplate
      icon={<UniversityGlassIcon size="1.4em" />}
      title={t('organizationsPage.title')}
      description={
        <span className="inline-flex items-center gap-1">
          {t('organizationsList.intro')}
          <InfoTip label={t('organizationsList.helpLabel')}>
            {t('organizationsPage.description')}
          </InfoTip>
        </span>
      }
      actions={<CreateOrganizationDialog />}
    >
      <OrganizationCards
        organizations={organizations}
        projectCounts={projectCounts}
        defaultIds={defaultIds}
        action={<CreateOrganizationDialog />}
      />
    </PageTemplate>
  )
}

// Route-level fallback for the loader's pending phase, matching
// the card list's footprint so the skeleton doesn't jump
// when real rows swap in.
function OrganizationsPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="organizations" />
      <TableSkeleton columnCount={3} />
    </div>
  )
}
