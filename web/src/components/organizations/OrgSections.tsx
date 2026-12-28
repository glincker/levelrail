import { copyText } from '@/lib/clipboard'
import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BracesGlassIcon,
  EllipsisGlassIcon,
  FolderGlassIcon,
  LockGlassIcon,
  TriangleAlertGlassIcon,
  UsersGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { InfoTip } from '../kit'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { toast } from '@/components/ui/toast'
import { formatRelativeTime } from '@/lib/relativeTime'
import { LoadError } from '../LoadError'
import { UserAvatar } from '../UserAvatar'
import { teamMembersQueryOptions } from '../../queries/teams'
import { useSetProjectOrganization } from '../../queries/organizations'
import type { ProjectResource } from '../../types/projectDetail'
import type { OrganizationResource } from '../../types/organization'
import { OrganizationEnvEditor } from '../OrganizationEnvEditor'
import { SharedEnvSecretsCard } from '../SharedEnvSecretsCard'
import { AddProjectsToOrgDialog } from './AddProjectsToOrgDialog'
import { DeleteOrganizationDialog } from '../DeleteOrganizationDialog'
import type { OrgAccess } from '@/lib/orgAccess'
import { TruncatedText } from '@/components/ui/TruncatedText'

const MEMBER_STACK_MAX = 8

// Section shell: anchor id for the contents list, icon and heading, optional header action.
export function OrgSection({
  id,
  icon,
  title,
  actions,
  tone,
  children,
}: {
  id: string
  icon: ReactNode
  title: string
  actions?: ReactNode
  tone?: 'danger'
  children: ReactNode
}) {
  return (
    <section
      id={id}
      aria-labelledby={`${id}-h`}
      className="scroll-mt-20 space-y-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2
          id={`${id}-h`}
          className={
            tone === 'danger'
              ? 'flex items-center gap-2 text-base font-semibold text-destructive'
              : 'flex items-center gap-2 text-base font-semibold'
          }
        >
          <span className="text-(--org-accent-fg) [&_svg]:size-5">{icon}</span>
          {title}
        </h2>
        {actions}
      </div>
      {children}
    </section>
  )
}

// Keeps the layout the same for every role; the API still enforces.
export function OrgLockedRow({
  id,
  icon,
  title,
  reason,
}: {
  id: string
  icon: ReactNode
  title: string
  reason: string
}) {
  return (
    <section id={id} className="scroll-mt-20">
      <div className="flex items-center gap-3 rounded-(--glinr-radius-card) bg-muted/40 px-4 py-3 text-sm text-muted-foreground ring-1 ring-foreground/10">
        <span className="[&_svg]:size-5">{icon}</span>
        <span className="font-medium text-foreground">{title}</span>
        <span className="inline-flex items-center gap-1">
          <LockGlassIcon className="size-4" aria-hidden="true" />
          {reason}
        </span>
      </div>
    </section>
  )
}

function ProjectCard({
  project,
  orgId,
  canEdit,
}: {
  project: ProjectResource
  orgId: string
  canEdit: boolean
}) {
  const { t } = useTranslation('settings')
  const unfile = useSetProjectOrganization()
  return (
    <Card size="sm" className="relative h-full">
      <div className="flex items-start gap-3 px-(--card-spacing)">
        <span className="inline-flex size-9 shrink-0 items-center justify-center rounded-md bg-(--org-accent-soft) text-(--org-accent-fg)">
          <FolderGlassIcon className="size-5" aria-hidden="true" />
        </span>
        <div className="min-w-0 flex-1">
          <TruncatedText
            as="p"
            text={project.name}
            className="truncate font-medium"
          />
          <p className="text-xs text-muted-foreground">
            {t('organizationsList.created', {
              defaultValue: 'Created {{when}}',
              when: formatRelativeTime(project.created_at),
            })}
          </p>
        </div>
        <DropdownMenu>
          <DropdownMenuTrigger
            aria-label={t('organizationDetail.projectActions', {
              name: project.name,
            })}
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-foreground/10 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            <EllipsisGlassIcon className="size-5" aria-hidden="true" />
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem
              onClick={() => {
                void copyText(project.id)
              }}
            >
              {t('organizationDetail.copyId')}
            </DropdownMenuItem>
            {canEdit ? (
              <DropdownMenuItem
                disabled={unfile.isPending}
                onClick={() => {
                  unfile.mutate(
                    { projectId: project.id, orgId: '' },
                    {
                      onError: (e) => {
                        toast.add({ title: e.message, type: 'error' })
                      },
                      onSuccess: () => {
                        toast.add({
                          title: t('organizationDetail.removed', {
                            name: project.name,
                          }),
                          type: 'success',
                        })
                      },
                    },
                  )
                }}
              >
                {t('organizationDetail.removeFromOrg')}
              </DropdownMenuItem>
            ) : null}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <div className="px-(--card-spacing)">
        <Link
          to="/projects/$id"
          params={{ id: project.id }}
          data-org={orgId}
          className="inline-flex"
        >
          <Button type="button" size="sm" variant="outline">
            {t('organizationDetail.open')}
          </Button>
        </Link>
      </div>
    </Card>
  )
}

export function OrgProjectsSection({
  orgId,
  projects,
  access,
}: {
  orgId: string
  projects: ProjectResource[]
  access: OrgAccess
}) {
  const { t } = useTranslation('settings')
  const fileLink = <AddProjectsToOrgDialog orgId={orgId} />
  return (
    <OrgSection
      id="org-projects"
      icon={<FolderGlassIcon />}
      title={t('organizationToc.projects')}
      actions={access.canFileProjects ? fileLink : undefined}
    >
      {projects.length === 0 ? (
        <EmptyState
          icon={<FolderGlassIcon className="size-6" />}
          title={t('organizationDetail.noProjects')}
          description={t('organizationDetail.noProjectsHint')}
          action={access.canFileProjects ? fileLink : null}
        />
      ) : (
        <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {projects.map((p) => (
            <li key={p.id}>
              <ProjectCard
                project={p}
                orgId={orgId}
                canEdit={access.canFileProjects}
              />
            </li>
          ))}
        </ul>
      )}
    </OrgSection>
  )
}

export function OrgMembersCard({
  orgId,
  canManage,
}: {
  orgId: string
  canManage: boolean
}) {
  const { t } = useTranslation('settings')
  const members = useQuery(teamMembersQueryOptions(orgId))
  const shown = (members.data ?? []).slice(0, MEMBER_STACK_MAX)
  return (
    <Card size="sm">
      <div className="flex flex-wrap items-center justify-between gap-3 px-(--card-spacing)">
        <div className="flex items-center gap-3">
          <UsersGlassIcon
            className="size-5 text-(--org-accent-fg)"
            aria-hidden="true"
          />
          <span className="font-medium">{t('organizationHome.members')}</span>
          <ul className="flex -space-x-1.5">
            {shown.map((m) => (
              <li key={m.user_id} title={m.display_name || m.email}>
                <UserAvatar
                  userId={m.user_id}
                  name={m.display_name || m.email}
                  size="xs"
                  className="ring-2 ring-card"
                />
              </li>
            ))}
          </ul>
        </div>
        {members.isLoadingError ? (
          <LoadError
            error={members.error}
            onRetry={() => void members.refetch()}
          />
        ) : null}
        <Link to="/settings/teams">
          <Button type="button" size="sm" variant="outline">
            {canManage
              ? t('organizationDetail.manageMembers')
              : t('organizationDetail.viewMembers')}
          </Button>
        </Link>
      </div>
    </Card>
  )
}

export function OrgVariablesSection({
  orgId,
  access,
}: {
  orgId: string
  access: OrgAccess
}) {
  const { t } = useTranslation('settings')
  if (!access.canSeeVariables) {
    return (
      <OrgLockedRow
        id="org-variables"
        icon={<BracesGlassIcon />}
        title={t('organizationToc.variables')}
        reason={t('organizationDetail.askOwner')}
      />
    )
  }
  return (
    <OrgSection
      id="org-variables"
      icon={<BracesGlassIcon />}
      title={t('organizationToc.variables')}
    >
      <Card size="sm">
        <div className="px-(--card-spacing)">
          <Tabs defaultValue="vars">
            <TabsList>
              <TabsTrigger value="vars">
                {t('organizationDetail.tabVars')}
              </TabsTrigger>
              <TabsTrigger value="secrets">
                <LockGlassIcon className="size-4" aria-hidden="true" />
                {t('organizationDetail.tabSecrets')}
              </TabsTrigger>
            </TabsList>
            <TabsContent value="vars" className="pt-3">
              <p className="mb-3 text-sm text-muted-foreground">
                {t('organizationDetail.varsNote')}
              </p>
              <OrganizationEnvEditor organizationId={orgId} bare />
            </TabsContent>
            <TabsContent value="secrets" className="pt-3">
              <p className="mb-3 flex items-center gap-1 text-sm text-muted-foreground">
                {t('organizationDetail.secretsNote')}
                <InfoTip label={t('organizationDetail.secretsHelpLabel')}>
                  {t('organizationDetail.secretsHelp')}
                </InfoTip>
              </p>
              {access.canWriteSecrets ? (
                <SharedEnvSecretsCard scope="organization" id={orgId} bare />
              ) : (
                <p className="flex items-center gap-1 text-sm text-muted-foreground">
                  <LockGlassIcon className="size-4" aria-hidden="true" />
                  {t('organizationDetail.askOwner')}
                </p>
              )}
            </TabsContent>
          </Tabs>
        </div>
      </Card>
    </OrgSection>
  )
}

export function OrgDangerSection({
  organization,
  isDefault,
  access,
  projectCount,
  onDeleted,
}: {
  organization: OrganizationResource
  isDefault: boolean
  access: OrgAccess
  projectCount: number
  onDeleted: () => void
}) {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)
  if (!access.canDelete && !isDefault) {
    return (
      <OrgLockedRow
        id="org-danger"
        icon={<TriangleAlertGlassIcon />}
        title={t('organizationToc.danger')}
        reason={t('organizationDetail.askOwner')}
      />
    )
  }
  return (
    <OrgSection
      id="org-danger"
      icon={<TriangleAlertGlassIcon />}
      title={t('organizationToc.danger')}
      tone="danger"
    >
      <Card size="sm" className="ring-destructive/30">
        <div className="flex flex-wrap items-center justify-between gap-3 px-(--card-spacing)">
          <p className="max-w-xl text-sm text-muted-foreground">
            {isDefault
              ? t('organizationsList.deleteDisabled')
              : t('organizationDetail.dangerNote')}
          </p>
          <Button
            type="button"
            variant="destructive"
            size="sm"
            disabled={!access.canDelete}
            onClick={() => {
              setOpen(true)
            }}
          >
            {t('organizationsList.delete')}
          </Button>
        </div>
        <DeleteOrganizationDialog
          id={organization.id}
          name={organization.name}
          projectCount={projectCount}
          open={open}
          onOpenChange={setOpen}
          onDeleted={onDeleted}
        />
      </Card>
    </OrgSection>
  )
}
