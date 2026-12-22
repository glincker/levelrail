import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CloudGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Progress } from '@/components/ui/progress'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  budgetPercent,
  formatMicros,
  worstBudget,
  type HubActivity,
  type HubPresentation,
  type HubServer,
  type ProviderHub,
} from '@/lib/providerHub'
import {
  BUDGET_BAR,
  capitalize,
  isActiveServer,
  serverVariant,
} from './hubFormat'
import { HubServerRowActions } from './HubServerRowActions'

const CARD = 'rounded-(--glinr-radius-card) border border-border bg-card'

function Figure({
  label,
  value,
  children,
}: {
  label: string
  value: string
  children?: React.ReactNode
}) {
  return (
    <div className={`${CARD} min-w-0 p-3`}>
      <p className="text-xs text-muted-foreground">{label}</p>
      <p className="truncate text-lg font-semibold tabular-nums">{value}</p>
      {children}
    </div>
  )
}

export function DataStrip({
  hub,
  presentation,
}: {
  hub: ProviderHub
  presentation: HubPresentation
}) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const { spend } = hub
  const active = hub.servers.items.filter(isActiveServer).length
  const worst = worstBudget(spend.budgets)
  const pct = worst ? budgetPercent(worst) : 0
  return (
    <section
      aria-label={t('strip.label')}
      className="grid grid-cols-2 gap-2 lg:grid-cols-4"
    >
      <Figure
        label={t('strip.active', { servers: presentation.terms.servers })}
        value={String(active)}
      />
      <Figure
        label={t('strip.burn')}
        value={t('strip.perHour', {
          price: formatMicros(spend.hourlyBurnMicros, spend.currency, {
            precise: true,
          }),
        })}
      />
      <Figure
        label={t('strip.committed')}
        value={formatMicros(spend.committedMicros, spend.currency)}
      />
      <Figure
        label={t('strip.budget')}
        value={worst ? `${pct}%` : t('strip.noBudget')}
      >
        {worst ? (
          <Progress
            value={pct}
            aria-label={t('strip.budgetBar', {
              state: t(`budget.${worst.state}`),
            })}
            className={BUDGET_BAR[worst.state]}
          />
        ) : null}
      </Figure>
    </section>
  )
}

function ServerRow({
  server,
  presentation,
}: {
  server: HubServer
  presentation: HubPresentation
}) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const unknown = server.state === 'unknown_outcome'
  const stateLabel = t(`serverState.${server.state}`, {
    defaultValue: server.state,
  })
  return (
    <li className="grid gap-x-3 gap-y-1 px-3 py-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)_auto_auto] sm:items-center">
      <span className="min-w-0 text-sm font-medium">
        <TruncatedText text={server.name} />
        <span className="block text-xs font-normal text-muted-foreground">
          <TruncatedText
            text={t('row.meta', {
              actor: server.actor || t('row.system'),
              when: formatRelativeTime(server.createdAt) || '-',
            })}
          />
        </span>
      </span>
      <span className="min-w-0 text-xs text-muted-foreground">
        <TruncatedText text={`${server.region} ${server.size}`.trim()} />
      </span>
      <span className="text-xs tabular-nums">
        {t('strip.perHour', {
          price: formatMicros(server.hourlyPriceMicros, server.currency, {
            precise: true,
          }),
        })}
      </span>
      <span className="flex flex-wrap items-center gap-1">
        <Badge variant={serverVariant(server.state)}>{stateLabel}</Badge>
        {server.countedInBudget ? (
          <Badge variant="muted">{t('row.counts')}</Badge>
        ) : null}
      </span>
      {unknown ? (
        <p className="flex items-start gap-1.5 text-xs text-tone-warning sm:col-span-5">
          <CircleAlertGlassIcon className="mt-0.5 size-4 shrink-0" />
          <span>
            {t('row.unknownOutcome', {
              server: presentation.terms.server,
            })}
          </span>
        </p>
      ) : null}
      <HubServerRowActions server={server} />
    </li>
  )
}

export function ServersSection({
  hub,
  presentation,
  addAction,
  hasMore,
  loadingMore,
  onMore,
}: {
  hub: ProviderHub
  presentation: HubPresentation
  addAction?: React.ReactNode
  hasMore: boolean
  loadingMore: boolean
  onMore: () => void
}) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const { server, servers } = presentation.terms
  const items = hub.servers.items
  return (
    <section aria-labelledby="hub-servers" className="space-y-2">
      <h2 id="hub-servers" className="text-sm font-medium">
        {t('servers.title', { Servers: capitalize(servers) })}
      </h2>
      {items.length === 0 ? (
        <EmptyState
          icon={<CloudGlassIcon className="size-6" />}
          compact
          title={t('servers.emptyTitle', { servers })}
          description={t('servers.emptyBody', { server })}
          action={addAction}
        />
      ) : (
        <ul className={`${CARD} divide-y divide-border`}>
          {items.map((s) => (
            <ServerRow
              key={s.provisionId}
              server={s}
              presentation={presentation}
            />
          ))}
        </ul>
      )}
      {hasMore ? (
        <Button
          variant="outline"
          size="sm"
          disabled={loadingMore}
          onClick={onMore}
        >
          {t('servers.more')}
        </Button>
      ) : null}
    </section>
  )
}

function OutcomeIcon({ outcome }: { outcome: string }) {
  if (outcome === 'ok' || outcome === 'success')
    return <CircleCheckGlassIcon className="size-4 text-tone-success" />
  if (outcome === 'failed' || outcome === 'error')
    return <CircleXGlassIcon className="size-4 text-tone-danger" />
  return <CircleAlertGlassIcon className="size-4 text-tone-warning" />
}

function ActivityRow({ event }: { event: HubActivity }) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  return (
    <li className="flex items-start gap-2 px-3 py-2">
      <span
        className="mt-0.5"
        role="img"
        aria-label={event.outcome || t('activity.unknown')}
      >
        <OutcomeIcon outcome={event.outcome} />
      </span>
      <span className="min-w-0 flex-1 text-sm">
        <span className="font-medium">{event.kind}</span>
        <span className="block text-xs text-muted-foreground">
          <TruncatedText text={event.message} />
        </span>
      </span>
      <span className="shrink-0 text-right text-xs text-muted-foreground">
        {formatRelativeTime(event.at)}
        {event.actor ? (
          <span className="block max-w-24 sm:max-w-40">
            <TruncatedText text={event.actor} />
          </span>
        ) : null}
      </span>
    </li>
  )
}

export function ActivitySection({ hub }: { hub: ProviderHub }) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  return (
    <section aria-labelledby="hub-activity" className="space-y-2">
      <h2 id="hub-activity" className="text-sm font-medium">
        {t('activity.title')}
      </h2>
      {hub.activity.length === 0 ? (
        <p className="text-xs text-muted-foreground">{t('activity.empty')}</p>
      ) : (
        <ul className={`${CARD} divide-y divide-border`}>
          {hub.activity.map((a, i) => (
            <ActivityRow key={`${a.at}-${i}`} event={a} />
          ))}
        </ul>
      )}
    </section>
  )
}

// ref: 5cc691b37b0a
