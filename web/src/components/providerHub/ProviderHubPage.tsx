import { useId } from 'react'
import { providerDisplayName } from '../../lib/nodeProviders/displayName'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CloudGlassIcon, ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { AddNodeWizard, type ProviderId } from '@/components/AddNodeWizard'
import { BrandTile } from '@/components/BrandLogoBadge'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { nodeProviderBrand } from '@/lib/providerBrands'
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  DEFAULT_HUB_PRESENTATION,
  type HubPresentation,
  type ProviderHub,
} from '@/lib/providerHub'
import { useProviderCatalog } from '@/queries/providerCatalog'
import { useProviderHub } from '@/queries/providerHub'
import { capitalize } from './hubFormat'
import {
  ActivitySection,
  DataStrip,
  ServersSection,
} from './ProviderHubSections'
import { SpendBudgetCard } from './SpendBudgetCard'
import { HubCapabilityCard, HUB_CAPABILITY_ANCHOR } from './HubCapabilityCard'
import { useCreateGate } from './useCreateGate'
import { HubActions } from './HubActions'
import type { HubAction } from './hubActionRules'

const CHIP_LINK =
  'inline-flex min-h-8 items-center gap-1 rounded-(--glinr-radius-control) border border-border bg-background px-2 text-xs hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring max-sm:min-h-8'

export function ConnectionChip({ hub }: { hub: ProviderHub }) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const { credential } = hub
  if (!credential.stored)
    return <Badge variant="muted">{t('conn.notConnected')}</Badge>
  if (credential.state === 'invalid')
    return <Badge variant="destructive">{t('conn.invalid')}</Badge>
  if (credential.state === 'ok')
    return <Badge variant="success">{t('conn.ok')}</Badge>
  return <Badge variant="warning">{t('conn.unknown')}</Badge>
}

function HubHeader({
  hub,
  presentation,
}: {
  hub: ProviderHub
  presentation: HubPresentation
}) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const { provider, plugin, credential } = hub
  const displayName = providerDisplayName(provider)
  const catalog = useProviderCatalog().data
  const brand =
    nodeProviderBrand(provider.id) ||
    catalog?.find((e) => e.id === provider.id)?.logo ||
    ''
  return (
    <section
      aria-label={t('header.label', { name: displayName })}
      className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-(--glinr-radius-card) border border-border bg-card p-3"
    >
      <BrandTile name={brand} label={displayName} size="md" />
      <div className="min-w-0 flex-1 basis-48">
        <p className="text-sm font-semibold">
          <TruncatedText text={displayName} />
        </p>
        {provider.summary ? (
          <p className="text-xs text-muted-foreground">
            <TruncatedText text={provider.summary} />
          </p>
        ) : null}
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        <ConnectionChip hub={hub} />
        {plugin?.version ? (
          <Badge variant="muted">
            {t('header.version', { v: plugin.version })}
          </Badge>
        ) : null}
        {plugin?.signed ? (
          <Badge variant="success">{t('header.signed')}</Badge>
        ) : null}
        {plugin?.updateAvailable ? (
          <Badge variant="warning">{t('header.update')}</Badge>
        ) : null}
        {provider.docsHome ? (
          <a
            className={CHIP_LINK}
            href={provider.docsHome}
            target="_blank"
            rel="noopener noreferrer"
          >
            {t('header.docs')}
            <ExternalLinkGlassIcon size="1em" aria-hidden="true" />
          </a>
        ) : null}
        {provider.consoleHome ? (
          <a
            className={CHIP_LINK}
            href={provider.consoleHome}
            target="_blank"
            rel="noopener noreferrer"
          >
            {t('header.console')}
            <ExternalLinkGlassIcon size="1em" aria-hidden="true" />
          </a>
        ) : null}
      </div>
      <p className="basis-full text-xs text-muted-foreground">
        {credential.stored
          ? t('credential.stored', {
              when:
                formatRelativeTime(credential.lastVerifiedAt) ||
                t('credential.never'),
            })
          : t('credential.none', { server: presentation.terms.server })}
      </p>
    </section>
  )
}

function Body({
  hub,
  presentation,
  hasMore,
  loadingMore,
  onMore,
  action,
  onActionHandled,
}: {
  hub: ProviderHub
  presentation: HubPresentation
  action?: HubAction
  onActionHandled?: () => void
  hasMore: boolean
  loadingMore: boolean
  onMore: () => void
}) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const { t: tx } = useTranslation('extensions')
  const { server } = presentation.terms
  const reason = t('readOnly')
  const reasonId = useId()
  const gate = useCreateGate(hub.provider.id, hub.credential.stored)
  const canAdd = hub.actions.canAddServer && !gate.blocked
  const addLabel = t('add', { server })
  const add = gate.blocked ? (
    <span className="flex items-center gap-2">
      <Button disabled aria-describedby="hub-add-blocked">
        {addLabel}
      </Button>
      <span id="hub-add-blocked" className="text-xs text-muted-foreground">
        {tx('capabilities.addBlocked')}{' '}
        <a
          href={`#${HUB_CAPABILITY_ANCHOR}`}
          className="underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          {tx('capabilities.fix')}
        </a>
      </span>
    </span>
  ) : canAdd ? (
    <AddNodeWizard
      preselect={hub.provider.id as ProviderId}
      highlight
      triggerLabel={addLabel}
    />
  ) : (
    <span className="flex flex-wrap items-center gap-2">
      <Button disabled aria-describedby={reasonId}>
        {addLabel}
      </Button>
      <span id={reasonId} className="text-xs text-muted-foreground">
        {reason}
      </span>
    </span>
  )
  const sections = {
    servers: (
      <ServersSection
        key="servers"
        hub={hub}
        presentation={presentation}
        addAction={
          hub.credential.stored ? undefined : (
            <ConnectCta
              id={hub.provider.id}
              reason={reason}
              can={hub.actions.canRotateCredential}
            />
          )
        }
        hasMore={hasMore}
        loadingMore={loadingMore}
        onMore={onMore}
      />
    ),
    activity: <ActivitySection key="activity" hub={hub} />,
  }
  return (
    <PageTemplate
      title={providerDisplayName(hub.provider)}
      width="wide"
      actions={
        <div className="flex items-center gap-2">
          {hub.credential.stored ? add : null}
          <HubActions
            hub={hub}
            requested={action}
            onRequestedHandled={onActionHandled}
          />
        </div>
      }
    >
      <div className="space-y-4">
        <HubHeader hub={hub} presentation={presentation} />
        <DataStrip hub={hub} presentation={presentation} />
        {hub.credential.stored ? (
          <HubCapabilityCard provider={hub.provider.id} />
        ) : null}
        <SpendBudgetCard hub={hub} />
        {presentation.sections.map((s) => sections[s])}
      </div>
    </PageTemplate>
  )
}

function ConnectCta({
  id,
  reason,
  can,
}: {
  id: string
  reason: string
  can: boolean
}) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const reasonId = useId()
  if (!can)
    return (
      <span className="flex flex-wrap items-center gap-2">
        <Button disabled aria-describedby={reasonId}>
          {t('connect')}
        </Button>
        <span id={reasonId} className="text-xs text-muted-foreground">
          {reason}
        </span>
      </span>
    )
  return (
    <Link
      to="/settings/node-providers"
      search={{ connect: id }}
      className={buttonVariants({ size: 'sm' })}
    >
      {t('connect')}
    </Link>
  )
}

export function ProviderHubPage({
  providerId,
  presentation = DEFAULT_HUB_PRESENTATION,
  action,
  onActionHandled,
}: {
  providerId: string
  presentation?: HubPresentation
  action?: HubAction
  onActionHandled?: () => void
}) {
  const { t } = useTranslation('hubs', { keyPrefix: 'providerHub' })
  const q = useProviderHub(providerId)
  const catalog = useProviderCatalog().data
  const pages = q.data?.pages ?? []
  const first = pages[0]
  if (q.isPending)
    return (
      <PageTemplate title={capitalize(providerId)} width="wide">
        <Skeleton decorative className="h-32 w-full" />
      </PageTemplate>
    )
  if (q.isError || !first) {
    const known = catalog?.find((e) => e.id === providerId)
    return (
      <PageTemplate title={known?.name ?? providerId} width="wide">
        <EmptyState
          icon={<CloudGlassIcon className="size-6" />}
          compact
          title={t('unavailable.title')}
          description={t('unavailable.body')}
          action={
            <Link
              to="/hubs"
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {t('unavailable.back')}
            </Link>
          }
        />
      </PageTemplate>
    )
  }
  // Later pages only extend the server list; everything else comes from page one.
  const merged: ProviderHub = {
    ...first,
    servers: {
      ...first.servers,
      items: pages.flatMap((p) => p?.servers.items ?? []),
      nextCursor: '',
    },
  }
  return (
    <Body
      hub={merged}
      presentation={presentation}
      action={action}
      onActionHandled={onActionHandled}
      hasMore={Boolean(q.hasNextPage)}
      loadingMore={q.isFetchingNextPage}
      onMore={() => void q.fetchNextPage()}
    />
  )
}

// ref: 84bf8c68c1b1
