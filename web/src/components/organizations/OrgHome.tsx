import { copyText } from '@/lib/clipboard'
import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  ClockGlassIcon,
  CopyGlassIcon,
  DatabaseGlassIcon,
  FolderGlassIcon,
  LayersGlassIcon,
  MailGlassIcon,
  UsersGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Tile, TileGrid, Timeline, type TimelineItem } from '@/components/kit'
import type { OrganizationResource } from '../../types/organization'
import {
  ORG_ACTIVITY_PAGE,
  orgSummaryQueryOptions,
  useOrgActivity,
  type OrgActivityItem,
} from '../../queries/organizationProfile'
import { OrgAvatar } from './OrgAvatar'
import { OrgBanner } from './OrgDesign'
import { resolveAccent, resolveBanner } from '@/lib/orgPresets'
import { TruncatedText } from '@/components/ui/TruncatedText'

function CountChip({
  icon,
  label,
  count,
  to,
}: {
  icon: ReactNode
  label: string
  count: number
  to?: '/projects' | '/settings/teams'
}) {
  const body = (
    <>
      {icon}
      <span className="font-semibold tabular-nums">{count}</span>
      {label}
    </>
  )
  const cls =
    'inline-flex items-center gap-1.5 rounded-full bg-(--org-accent-soft) px-2.5 py-1 text-xs text-(--org-accent-fg)'
  return (
    <li>
      {to ? (
        <Link
          to={to}
          className={`${cls} hover:bg-foreground/10 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none`}
        >
          {body}
        </Link>
      ) : (
        <span className={cls}>{body}</span>
      )}
    </li>
  )
}

function toTimeline(
  items: OrgActivityItem[],
  label: (a: string) => string,
): TimelineItem[] {
  return items.map((e) => ({
    id: e.id,
    at: e.created_at,
    icon: <ClockGlassIcon aria-hidden="true" />,
    title: label(e.action),
    detail: [e.subject, e.detail].filter(Boolean).join(' '),
    actor: e.actor_name,
  }))
}

export interface OrgHomeProps {
  organization: OrganizationResource
  // Header action slot, e.g. the Edit profile button.
  actions?: ReactNode
}

const DESCRIPTION_CLAMP = 140

export function OrgHome({ organization, actions }: OrgHomeProps) {
  const [expanded, setExpanded] = useState(false)
  const { t } = useTranslation('settings')
  const summary = useQuery(orgSummaryQueryOptions(organization.id))
  const [more, setMore] = useState(false)
  const activity = useOrgActivity(organization.id, more)
  const [copied, setCopied] = useState(false)

  const data = summary.data
  const counts = data?.counts
  const loaded = data !== undefined
  const failing = data?.failing_apps.names ?? []

  const seen = new Set<string>()
  const merged: OrgActivityItem[] = []
  for (const e of [
    ...(data?.activity ?? []),
    ...(activity.data?.pages.flatMap((p) => p.items) ?? []),
  ]) {
    if (!seen.has(e.id)) {
      seen.add(e.id)
      merged.push(e)
    }
  }
  const canShowMore = more
    ? activity.hasNextPage
    : (data?.activity.length ?? 0) >= ORG_ACTIVITY_PAGE

  const label = (a: string) =>
    t(`organizationHome.actions.${a.replaceAll('.', '_')}`, { defaultValue: a })
  const retry = () => void summary.refetch()
  const err = {
    error: summary.isError,
    errorLabel: t('organizationHome.loadFailed'),
    onRetry: retry,
  }

  function copySlug() {
    if (!organization.slug) return
    void copyText(organization.slug, () => {
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1500)
    })
  }

  return (
    <div className="space-y-4">
      <div
        data-org-accent={resolveAccent(organization.accent)}
        className="overflow-hidden rounded-(--glinr-radius-card) bg-card shadow-card ring-1 ring-foreground/10"
      >
        <OrgBanner
          banner={resolveBanner(organization.banner)}
          accent={resolveAccent(organization.accent)}
          imageUrl={organization.banner_image_url}
        />
        <div className="px-(--glinr-card-pad) pb-(--glinr-card-pad)">
          <div className="flex flex-wrap items-end gap-x-4 gap-y-2">
            <OrgAvatar
              id={organization.id}
              name={organization.name}
              avatarUrl={organization.avatar_url}
              size="lg"
              className="-mt-10 size-20 rounded-2xl text-2xl shadow-md ring-2 ring-white/80 dark:ring-white/15"
            />
            <div className="min-w-0 flex-1 self-end">
              <TruncatedText
                as="h2"
                text={organization.name}
                className="truncate text-xl font-semibold"
              />
              <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
                {organization.slug ? (
                  <>
                    <code className="rounded bg-muted px-1.5 py-0.5 text-xs">
                      {organization.slug}
                    </code>
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      onClick={copySlug}
                    >
                      <CopyGlassIcon size="1.2em" aria-hidden="true" />
                      {copied
                        ? t('organizationHome.copied')
                        : t('organizationHome.copySlug')}
                    </Button>
                  </>
                ) : (
                  <span>{t('organizationHome.noSlug')}</span>
                )}
              </div>
            </div>
            {actions}
          </div>
          {organization.description ? (
            <div className="mt-3 max-w-3xl text-sm">
              <p className={expanded ? '' : 'line-clamp-2'}>
                {organization.description}
              </p>
              {organization.description.length > DESCRIPTION_CLAMP ? (
                <button
                  type="button"
                  aria-expanded={expanded}
                  className="mt-0.5 rounded text-xs text-muted-foreground underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                  onClick={() => {
                    setExpanded((v) => !v)
                  }}
                >
                  {expanded
                    ? t('organizationDetail.showLess')
                    : t('organizationDetail.showMore')}
                </button>
              ) : null}
            </div>
          ) : null}
          {loaded ? (
            <ul
              aria-label={t('organizationToc.counts')}
              className="mt-3 flex flex-wrap gap-2"
            >
              <CountChip
                icon={<UsersGlassIcon size="1.2em" aria-hidden="true" />}
                label={t('organizationHome.members')}
                count={counts?.members ?? 0}
                to="/settings/teams"
              />
              <CountChip
                icon={<FolderGlassIcon size="1.2em" aria-hidden="true" />}
                label={t('organizationHome.projects')}
                count={counts?.projects ?? 0}
                to="/projects"
              />
              <CountChip
                icon={<LayersGlassIcon size="1.2em" aria-hidden="true" />}
                label={t('organizationHome.environments')}
                count={counts?.environments ?? 0}
              />
              {(counts?.pending_invites ?? 0) > 0 ? (
                <CountChip
                  icon={<MailGlassIcon size="1.2em" aria-hidden="true" />}

                  label={t('organizationHome.pendingInvites')}
                  count={counts?.pending_invites ?? 0}
                  to="/settings/teams"
                />
              ) : null}
            </ul>
          ) : null}
        </div>
      </div>

      <TileGrid>
        <Tile
          title={t('organizationHome.workloads')}
          size="M"
          icon={<BoxGlassIcon />}
          loading={summary.isPending}
          empty={loaded && counts?.apps === 0 && counts?.databases === 0}
          hideWhenEmpty
          {...err}
        >
          <div className="space-y-3">
            <div className="flex flex-wrap gap-6">
              <span className="flex items-center gap-2">
                <BoxGlassIcon size="1.3em" aria-hidden="true" />
                <span className="text-2xl font-semibold tabular-nums">
                  {counts?.apps ?? 0}
                </span>
                {t('organizationHome.apps')}
              </span>
              <span className="flex items-center gap-2">
                <DatabaseGlassIcon size="1.3em" aria-hidden="true" />
                <span className="text-2xl font-semibold tabular-nums">
                  {counts?.databases ?? 0}
                </span>
                {t('organizationHome.databases')}
              </span>
            </div>
            {failing.length > 0 ? (
              <div>
                <p className="text-xs font-medium text-tone-danger-fg">
                  {t('organizationHome.failing', {
                    count: data?.failing_apps.count ?? failing.length,
                  })}
                </p>
                <ul className="mt-1 flex flex-wrap gap-1.5">
                  {failing.map((name) => (
                    <li key={name}>
                      <Link
                        to="/apps/$name/overview"
                        params={{ name }}
                        className="rounded border border-tone-danger-border bg-tone-danger-soft px-2 py-0.5 text-xs text-tone-danger-fg focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                      >
                        {name}
                      </Link>
                    </li>
                  ))}
                </ul>
              </div>
            ) : null}
          </div>
        </Tile>
        <Tile
          title={t('organizationHome.activity')}
          size="L"
          icon={<ClockGlassIcon />}
          loading={summary.isPending}
          empty={loaded && merged.length === 0}
          hideWhenEmpty
          {...err}
          footer={
            canShowMore ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={activity.isFetching}
                onClick={() => {
                  if (more) void activity.fetchNextPage()
                  else setMore(true)
                }}
              >
                {t('organizationHome.showMore')}
              </Button>
            ) : undefined
          }
        >
          <Timeline items={toTimeline(merged, label)} />
        </Tile>
      </TileGrid>
    </div>
  )
}
