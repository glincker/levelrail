import { useContext } from 'react'
import { createPortal } from 'react-dom'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ChevronRightGlassIcon, HouseGlassIcon } from '@thesvg/ui-react'
import { useProjectListOptional } from '../queries/projects'
import { useOrganizationListOptional } from '../queries/organizations'
import { useEnvironmentListOptional } from '../queries/environments'
import { cn } from '@/lib/utils'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { BreadcrumbSlotContext } from './shell/breadcrumbSlot'

interface BreadcrumbsProps {
  // Set directly on the organization detail route itself, where there is
  // no project in context to derive it from. Every other call site
  // leaves this unset and lets it resolve from project.org_id below.
  organizationId?: string
  projectId?: string
  environmentId?: string
  appName?: string
  page?: string
}

export const CRUMB_LINK_CLASS =
  'text-muted-foreground hover:text-foreground max-sm:-my-1.5 max-sm:inline-flex max-sm:min-h-8 max-sm:items-center'
export const CRUMB_CURRENT_CLASS = 'font-medium text-foreground'

function Separator() {
  return (
    <ChevronRightGlassIcon
      className="size-4.5 shrink-0 text-muted-foreground/50"
      aria-hidden="true"
    />
  )
}

// Renders Home > Organization > Project > Environment > App > page,
// skipping any segment whose id is absent (an app with no project set is
// the common case, not an edge case). Names come from the same optional,
// non-suspense list queries AppOverview.tsx already resolves project_id/
// environment_id through: a slow or failed name lookup just means that
// segment doesn't render yet, or falls back to the raw id, never a
// crash or a link built from data that isn't there.
export function Breadcrumbs({
  organizationId,
  projectId,
  environmentId,
  appName,
  page,
}: BreadcrumbsProps) {
  const { t } = useTranslation()
  const slot = useContext(BreadcrumbSlotContext)
  const projectList = useProjectListOptional()
  const project = projectId
    ? projectList.data?.find((p) => p.id === projectId)
    : undefined
  const resolvedOrgId = organizationId ?? project?.org_id
  const organizationList = useOrganizationListOptional(Boolean(resolvedOrgId))
  const organization = resolvedOrgId
    ? organizationList.data?.find((o) => o.id === resolvedOrgId)
    : undefined
  const environmentList = useEnvironmentListOptional(projectId ?? '')
  const environment = environmentId
    ? environmentList.data?.find((e) => e.id === environmentId)
    : undefined

  // Directly on the organization page the trail is Settings > Organizations.
  const settingsTrail = Boolean(organizationId) && !projectId
  const hasAfterOrg = Boolean(projectId)
  const hasAfterProject =
    Boolean(environmentId) || Boolean(appName) || Boolean(page)
  const hasAfterEnvironment = Boolean(appName) || Boolean(page)
  const hasAfterApp = Boolean(page)

  if (slot?.hidden) return null

  const trail = (
    <nav
      aria-label={t('shell.breadcrumb.label')}
      className={cn(
        'flex items-center gap-1.5',
        // In the header: one line, and only the last two levels on a phone.
        slot
          ? 'min-w-0 overflow-hidden whitespace-nowrap p-1 text-sm max-sm:gap-1 max-sm:[&>*:nth-last-child(n+4)]:hidden'
          : 'flex-wrap text-xs',
      )}
    >
      <Link
        to="/"
        className={CRUMB_LINK_CLASS}
        aria-label={t('shell.breadcrumb.home')}
      >
        <HouseGlassIcon className="size-5" aria-hidden="true" />
      </Link>

      {settingsTrail ? (
        <>
          <Separator />
          <TruncatedText
            as={Link}
            text={t('shell.breadcrumb.settings', { defaultValue: 'Settings' })}
            className={CRUMB_LINK_CLASS}
            tagProps={{ to: '/settings' }}
          />
          <Separator />
          <TruncatedText
            as={Link}
            text={t('shell.breadcrumb.organizations', {
              defaultValue: 'Organizations',
            })}
            className={CRUMB_LINK_CLASS}
            tagProps={{ to: '/settings/organizations' }}
          />
        </>
      ) : null}

      {resolvedOrgId ? (
        <>
          <Separator />
          {hasAfterOrg ? (
            <TruncatedText
              as={Link}
              text={organization?.name ?? resolvedOrgId}
              className={CRUMB_LINK_CLASS}
              tagProps={{
                to: '/organizations/$id',
                params: { id: resolvedOrgId },
              }}
            />
          ) : (
            <TruncatedText
              text={organization?.name ?? resolvedOrgId}
              className={CRUMB_CURRENT_CLASS}
              tagProps={{ 'aria-current': 'page' }}
            />
          )}
        </>
      ) : null}

      {projectId ? (
        <>
          <Separator />
          {slot ? (
            slot.renderProject(projectId)
          ) : hasAfterProject ? (
            <TruncatedText
              as={Link}
              text={project?.name ?? projectId}
              className={CRUMB_LINK_CLASS}
              tagProps={{ to: '/projects/$id', params: { id: projectId } }}
            />
          ) : (
            <TruncatedText
              text={project?.name ?? projectId}
              className={CRUMB_CURRENT_CLASS}
              tagProps={{ 'aria-current': 'page' }}
            />
          )}
        </>
      ) : null}

      {environmentId ? (
        <>
          <Separator />
          {projectId ? (
            hasAfterEnvironment ? (
              <TruncatedText
                as={Link}
                text={environment?.name ?? environmentId}
                className={CRUMB_LINK_CLASS}
                tagProps={{
                  to: '/projects/$id/environments/$envId',
                  params: { id: projectId, envId: environmentId },
                }}
              />
            ) : (
              <TruncatedText
                text={environment?.name ?? environmentId}
                className={CRUMB_CURRENT_CLASS}
                tagProps={{ 'aria-current': 'page' }}
              />
            )
          ) : (
            // No project id to build /projects/$id/environments/$envId
            // from: render the label without a link rather than guess a
            // broken path.
            <TruncatedText
              text={environment?.name ?? environmentId}
              className="italic text-muted-foreground"
            />
          )}
        </>
      ) : null}

      {appName ? (
        <>
          <Separator />
          {hasAfterApp ? (
            <TruncatedText
              as={Link}
              text={appName}
              className={CRUMB_LINK_CLASS}
              tagProps={{
                to: '/apps/$name/overview',
                params: { name: appName },
              }}
            />
          ) : (
            <TruncatedText
              text={appName}
              className={CRUMB_CURRENT_CLASS}
              tagProps={{ 'aria-current': 'page' }}
            />
          )}
        </>
      ) : null}

      {page ? (
        <>
          <Separator />
          <TruncatedText
            text={page}
            className={CRUMB_CURRENT_CLASS}
            tagProps={{ 'aria-current': 'page' }}
          />
        </>
      ) : null}
    </nav>
  )
  if (!slot) return trail
  return slot.element ? createPortal(trail, slot.element) : null
}
