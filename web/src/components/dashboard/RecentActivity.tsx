import { useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  CircleCheckGlassIcon,
  CirclePauseGlassIcon,
  CircleXGlassIcon,
  HandGlassIcon,
  RocketGlassIcon,
  ShieldAlertGlassIcon,
} from '@thesvg/ui-react'
import { RelativeTime, SkeletonList, type Tone } from '@/components/kit'
import { LoadError } from '@/components/LoadError'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import type { AppListEntry } from '../../types/appDetail'
import {
  deployRows,
  type DeployRow,
  type DeployRowStatus,
} from '../../lib/dashboardHome'
import { readLastHomeVisit, writeLastHomeVisit } from '../../lib/lastHomeVisit'
import { deploymentsRecentOptions } from '../../queries/deployments'
import { AppLogo } from '../apps/AppMetaChips'
import { FLOATING_CARD } from './cardStyle'
import { useScopeName } from './useScopeName'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { ClipReveal } from '@/components/ui/ClipReveal'

const ROWS_SHOWN = 6

const STATUS_VIEW: Record<DeployRowStatus, { tone: Tone; icon: ReactNode }> = {
  succeeded: {
    tone: 'success',
    icon: <CircleCheckGlassIcon className="text-tone-success" size="1.4em" />,
  },
  failed: {
    tone: 'danger',
    icon: <CircleXGlassIcon className="text-tone-danger" size="1.4em" />,
  },
  running: {
    tone: 'info',
    icon: <LevelrailLoader size="row" decorative />,
  },
  held: { tone: 'warning', icon: <CirclePauseGlassIcon size="1.4em" /> },
  awaiting_approval: {
    tone: 'warning',
    icon: <HandGlassIcon size="1.4em" />,
  },
  superseded: { tone: 'neutral', icon: <RocketGlassIcon size="1.4em" /> },
  queued: { tone: 'neutral', icon: <CirclePauseGlassIcon size="1.4em" /> },
  canceled: {
    tone: 'neutral',
    icon: <CircleXGlassIcon className="text-tone-danger" size="1.4em" />,
  },
  refused: {
    tone: 'warning',
    icon: <ShieldAlertGlassIcon size="1.4em" />,
  },
  pending: { tone: 'warning', icon: <CirclePauseGlassIcon size="1.4em" /> },
  rolled_back: { tone: 'neutral', icon: <RocketGlassIcon size="1.4em" /> },
}

function Row({
  row,
  icon,
  last,
  isNew,
}: {
  row: DeployRow
  icon?: string
  isNew: boolean
  last: boolean
}) {
  const { t } = useTranslation('dashboard')
  const view = STATUS_VIEW[row.status]
  return (
    <li className="relative flex gap-3 pb-4 last:pb-0">
      {last ? null : (
        <span
          aria-hidden="true"
          className="absolute top-8 bottom-0 left-4 w-px -translate-x-1/2 bg-border"
        />
      )}
      <AppLogo image={row.image} icon={icon} />
      <Link
        to="/apps/$name/deploys"
        params={{ name: row.app }}
        className="-mx-2 -my-1 flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-0.5 rounded-lg px-2 py-1 transition-colors hover:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none"
      >
        <span className="min-w-0 flex-1 basis-40">
          <span className="block truncate text-sm font-medium text-foreground">
            <ClipReveal text={row.app} />
            {row.app}
          </span>
          {isNew ? (
            <span className="text-xs font-medium text-tone-info">
              {t('deploys.new')}
            </span>
          ) : null}
          {row.detail ? (
            <span className="block truncate font-mono text-xs text-muted-foreground">
              <ClipReveal text={row.detail} />
              {row.detail}
            </span>
          ) : null}
        </span>
        <span
          className={cn(
            'inline-flex shrink-0 items-center gap-1 text-xs font-medium [&_svg]:size-5',
            TONE[view.tone].text,
          )}
        >
          <span aria-hidden="true">{view.icon}</span>
          {t(`deploys.status.${row.status}`)}
        </span>
        <span className="shrink-0 text-xs whitespace-nowrap text-muted-foreground">
          <RelativeTime at={row.at} live />
        </span>
      </Link>
    </li>
  )
}

export function RecentActivity({
  sample,
  since,
}: {
  sample: AppListEntry[]
  /** Previous visit read by the page, so another card writing the time first does not hide the marks. */
  since?: number | null
}) {
  const { t } = useTranslation('dashboard')
  const { data, isPending, error, refetch } = useQuery(
    deploymentsRecentOptions(ROWS_SHOWN),
  )
  // Read once so the marks stay put while this visit is recorded.
  const [stored] = useState(readLastHomeVisit)
  const lastVisit = since === undefined ? stored : since
  useEffect(() => {
    writeLastHomeVisit()
  }, [])
  const scoped = useScopeName() !== ''
  const rows = deployRows(data ?? [])
  return (
    <section
      aria-label={t('deploys.title')}
      className={cn('space-y-3 p-4 sm:p-5', FLOATING_CARD)}
    >
      <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
        {t('deploys.title')}
      </h2>
      {isPending ? (
        <SkeletonList rows={4} />
      ) : error && rows.length === 0 ? (
        <LoadError error={error} onRetry={() => void refetch()} />
      ) : rows.length === 0 ? (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm text-muted-foreground">
          <p>
            {t(
              scoped && sample.length === 0
                ? 'deploys.emptyScoped'
                : 'deploys.empty',
            )}
          </p>
          <Link
            to="/settings/git-connections"
            className="font-medium text-foreground underline underline-offset-4 pointer-coarse:min-h-10"
          >
            {t('deploys.connectRepo')}
          </Link>
        </div>
      ) : (
        <ol className="flex flex-col">
          {rows.map((row, i) => (
            <Row
              key={row.id}
              row={row}
              icon={sample.find((a) => a.name === row.app)?.icon}
              last={i === rows.length - 1}
              isNew={lastVisit !== null && Date.parse(row.at) > lastVisit}
            />
          ))}
        </ol>
      )}
    </section>
  )
}
