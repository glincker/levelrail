import { useMemo, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  EllipsisGlassIcon,
  UsersGlassIcon,
  FolderGlassIcon,
  SearchGlassIcon,
  TrashGlassIcon,
  UniversityGlassIcon,
} from '@thesvg/ui-react'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { EmptyState } from '@/components/ui/empty-state'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import { DeleteOrganizationDialog } from '../DeleteOrganizationDialog'
import type { OrganizationResource } from '../../types/organization'
import { OrgAvatar } from './OrgAvatar'
import { OrgBanner } from './OrgDesign'
import { resolveAccent, resolveBanner } from '@/lib/orgPresets'

// Search and sort only earn their space once the list stops fitting at a glance.
export const ORG_FILTER_THRESHOLD = 5

type SortKey = 'name' | 'newest'

export interface OrganizationCardsProps {
  organizations: OrganizationResource[]
  // Project count per organization id, undefined while unknown.
  projectCounts?: Record<string, number>
  defaultIds?: ReadonlySet<string>
  action?: ReactNode
}

export function OrganizationCards({
  organizations,
  projectCounts,
  defaultIds,
  action,
}: OrganizationCardsProps) {
  const { t } = useTranslation('settings')
  const [query, setQuery] = useState('')
  const [sort, setSort] = useState<SortKey>('name')
  const showFilters = organizations.length > ORG_FILTER_THRESHOLD

  const visible = useMemo(() => {
    const q = showFilters ? query.trim().toLowerCase() : ''
    const rows = organizations.filter((o) => o.name.toLowerCase().includes(q))
    return [...rows].sort((a, b) =>
      sort === 'newest'
        ? Date.parse(b.created_at) - Date.parse(a.created_at)
        : a.name.localeCompare(b.name),
    )
  }, [organizations, query, sort, showFilters])

  if (organizations.length === 0) {
    return (
      <EmptyState
        icon={<UniversityGlassIcon className="size-6" />}
        title={t('organizationsList.emptyTitle')}
        description={t('organizationsList.emptyDescription')}
        action={action}
      />
    )
  }

  return (
    <div className="space-y-3">
      {showFilters ? (
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-48 flex-1">
            <SearchGlassIcon
              className="pointer-events-none absolute top-1/2 left-2.5 size-5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              type="search"
              className="pl-9"
              aria-label={t('organizationsList.search')}
              placeholder={t('organizationsList.search')}
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
              }}
            />
          </div>
          <NativeSelect
            aria-label={t('organizationsList.sortLabel')}
            value={sort}
            onChange={(e) => {
              setSort(e.target.value === 'newest' ? 'newest' : 'name')
            }}
          >
            <option value="name">{t('organizationsList.sortName')}</option>
            <option value="newest">{t('organizationsList.sortNewest')}</option>
          </NativeSelect>
        </div>
      ) : null}
      {visible.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('organizationsList.noMatches')}
        </p>
      ) : (
        <ul
          aria-label={t('tables.organizations')}
          className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3"
        >
          {visible.map((org) => (
            <li key={org.id}>
              <OrganizationCard
                org={org}
                projectCount={org.project_count ?? projectCounts?.[org.id]}
                isDefault={org.is_default ?? defaultIds?.has(org.id) === true}
              />
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function OrganizationCard({
  org,
  projectCount,
  isDefault,
}: {
  org: OrganizationResource
  projectCount?: number
  isDefault: boolean
}) {
  const { t } = useTranslation('settings')
  const [confirmOpen, setConfirmOpen] = useState(false)
  return (
    <Card
      size="sm"
      className="relative h-full gap-3 transition-colors focus-within:ring-2 focus-within:ring-ring hover:bg-foreground/5"
    >
      <div
        data-org-accent={resolveAccent(org.accent)}
        className="-mt-(--card-spacing)"
      >
        <OrgBanner
          banner={resolveBanner(org.banner)}
          accent={resolveAccent(org.accent)}
          imageUrl={org.banner_image_url}
          className="h-16 sm:h-16"
        />
      </div>
      <div
        data-org-accent={resolveAccent(org.accent)}
        className="flex items-start gap-3 px-(--card-spacing)"
      >
        <OrgAvatar
          id={org.id}
          name={org.name}
          avatarUrl={org.avatar_url}
          size="lg"
          className="-mt-9 size-11 rounded-xl text-base shadow-md ring-2 ring-white/80 dark:ring-white/15"
        />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <Link
              to="/organizations/$id"
              params={{ id: org.id }}
              className="truncate font-medium text-foreground outline-none after:absolute after:inset-0 after:content-['']"
            >
              {org.name}
            </Link>
            {isDefault ? (
              <span className="shrink-0 rounded-full bg-(--org-accent-soft) px-2 py-0.5 text-xs font-medium text-(--org-accent-fg)">
                {t('organizationsList.defaultBadge')}
              </span>
            ) : null}
          </div>
          {org.description ? (
            <p className="mt-0.5 line-clamp-1 text-sm text-muted-foreground">
              {org.description}
            </p>
          ) : null}
          <p className="mt-1 flex flex-wrap items-center gap-x-3 text-xs text-muted-foreground">
            {projectCount !== undefined ? (
              <span className="inline-flex items-center gap-1">
                <FolderGlassIcon className="size-4" aria-hidden="true" />
                {t('organizationsList.projects', { count: projectCount })}
              </span>
            ) : null}
            {org.app_count !== undefined ? (
              <span className="inline-flex items-center gap-1">
                <BoxGlassIcon className="size-4" aria-hidden="true" />
                {t('organizationsList.apps', { count: org.app_count })}
              </span>
            ) : null}
            {org.member_count !== undefined ? (
              <span className="inline-flex items-center gap-1">
                <UsersGlassIcon className="size-4" aria-hidden="true" />
                {t('organizationsList.members', { count: org.member_count })}
              </span>
            ) : null}
            <Tooltip>
              <TooltipTrigger
                render={
                  <time dateTime={org.created_at}>
                    {t('organizationsList.created', {
                      when: formatRelativeTime(org.created_at),
                    })}
                  </time>
                }
              />
              <TooltipContent>
                {formatAbsoluteTime(org.created_at)}
              </TooltipContent>
            </Tooltip>
          </p>
        </div>
        <DropdownMenu>
          <DropdownMenuTrigger
            aria-label={t('organizationsList.actions', { name: org.name })}
            className="relative z-10 inline-flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-foreground/10 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            <EllipsisGlassIcon className="size-5" aria-hidden="true" />
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem
              disabled={isDefault}
              title={
                isDefault ? t('organizationsList.deleteDisabled') : undefined
              }
              className="text-destructive data-disabled:opacity-50"
              onClick={() => {
                setConfirmOpen(true)
              }}
            >
              <TrashGlassIcon className="size-5" aria-hidden="true" />
              {t('organizationsList.delete')}
              {isDefault ? (
                <span className="sr-only">
                  {t('organizationsList.deleteDisabled')}
                </span>
              ) : null}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <DeleteOrganizationDialog
        id={org.id}
        name={org.name}
        projectCount={projectCount}
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
      />
    </Card>
  )
}
