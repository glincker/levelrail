import { Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloudCheckGlassIcon } from '@thesvg/ui-react'
import { BrandTile } from '@/components/BrandLogoBadge'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { fixUrl, hubAction } from '@/lib/cloudflareHub'
import { ApiError } from '../../lib/apiError'
import { useGrantsMe } from '../../queries/cloudflareGrants'
import {
  useCloudflareHub,
  useRecheckCloudflare,
  type CloudflareHub,
} from '../../queries/cloudflareHub'
import {
  isInventoryAbsent,
  useInventorySummary,
} from '../../queries/cloudflareInventory'
import { findHub, useHubs } from '@/queries/hubs'
import { PageTemplate } from '../shell/PageTemplate'
import { CloudflareAccounts } from './CloudflareAccounts'
import { TOKEN_INPUT_ID } from './ConnectSteps'
import { HubFreshness } from './HubFreshness'
import { RotateToken } from './RotateToken'
import { SyncStrip } from './SyncStrip'
import {
  availableTabs,
  CLOUDFLARE_TABS,
  panelId,
  tabId,
  type DnsFocus,
} from './tabRegistry'
import { TabStrip } from './TabStrip'
import { TokenGauge } from './TokenGauge'

// Brand name, not translated.
const BRAND = 'Cloudflare'

function HeaderAction({
  hub,
  now,
  canWrite,
  onConnect,
}: Readonly<{
  hub: CloudflareHub
  now: number
  canWrite: boolean
  onConnect: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const recheck = useRecheckCloudflare()
  const action = hubAction(hub, now)
  if (action === 'connect') {
    return (
      <Button type="button" size="sm" disabled={!canWrite} onClick={onConnect}>
        {t('connect')}
      </Button>
    )
  }
  if (action === 'fix') {
    return (
      <a
        href={fixUrl(hub)}
        target="_blank"
        rel="noreferrer noopener"
        className={buttonVariants({ size: 'sm' })}
      >
        {t('fixPermissions')}
      </a>
    )
  }
  if (action === 'rotate' && hub.check) {
    return <RotateToken check={hub.check} canWrite={canWrite} primary />
  }
  return (
    <Button
      type="button"
      size="sm"
      disabled={!canWrite || recheck.isPending}
      onClick={() => recheck.mutate()}
    >
      {recheck.isPending ? t('rechecking') : t('recheck')}
    </Button>
  )
}

export function CloudflareHubPage({
  initialTab,
  initialFocus,
  onTabChange,
}: {
  initialTab?: string
  onTabChange?: (id: string) => void
  initialFocus?: DnsFocus
}) {
  const { t } = useTranslation('cloudflareHub')
  const isRoot = useGrantsMe().data?.root === true
  const hub = useCloudflareHub()
  const health = findHub(useHubs().data, 'cloudflare')
  const [tab, setTabState] = useState(initialTab ?? 'overview')
  // The URL tab param stays the source of truth when it changes after mount.
  const [seenTab, setSeenTab] = useState(initialTab)
  if (initialTab !== seenTab) {
    setSeenTab(initialTab)
    setTabState(initialTab ?? 'overview')
  }
  const setTab = (id: string) => {
    setTabState(id)
    onTabChange?.(id)
  }
  const [focus, setFocus] = useState<DnsFocus | undefined>(initialFocus)
  const selectTab = (id: string, next?: DnsFocus) => {
    setFocus(next)
    setTab(id)
  }
  // Captured once so the gauge does not shift between renders.
  const [now] = useState(() => Date.now())
  const unavailable = hub.error instanceof ApiError && hub.error.status === 501
  const data = hub.data
  const summary = useInventorySummary(data?.check?.valid === true)
  const noInventory = isInventoryAbsent(summary.error)
  const tabs = (data ? availableTabs(data) : []).filter(
    (x) =>
      (x.id !== 'drift' || (summary.data !== undefined && !noInventory)) &&
      (!x.rootOnly || isRoot),
  )
  const current = tabs.find((x) => x.id === tab) ?? tabs[0]
  const Active = current
    ? CLOUDFLARE_TABS.find((x) => x.id === current.id)?.Component
    : undefined

  const connect = () => {
    setTab('overview')
    window.requestAnimationFrame(() =>
      document.getElementById(TOKEN_INPUT_ID)?.focus(),
    )
  }
  const icon = <CloudCheckGlassIcon className="size-6" />

  return (
    <PageTemplate
      logo={<BrandTile name="cloudflare" label={BRAND} size="lg" labelled />}
      title={t('title')}
      description={data?.connected ? undefined : t('description')}
      status={
        health?.status === 'degraded' ? (
          <span className="flex flex-wrap items-center gap-2">
            <Badge
              variant="warning"
              aria-describedby={health.error ? 'cf-degraded' : undefined}
            >
              {t('degraded')}
            </Badge>
            {health.error ? (
              <span id="cf-degraded" className="text-xs text-muted-foreground">
                {health.error}
              </span>
            ) : null}
          </span>
        ) : data?.connected && data.check ? (
          <Badge variant={data.check.valid ? 'success' : 'destructive'}>
            {data.check.valid ? t('valid') : t('invalid')}
          </Badge>
        ) : data ? (
          <Badge variant="muted">{t('notConnected')}</Badge>
        ) : undefined
      }
      actions={
        data ? (
          <HeaderAction
            hub={data}
            now={now}
            canWrite={isRoot}
            onConnect={connect}
          />
        ) : undefined
      }
      banners={
        data?.connected && data.check ? (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <TokenGauge check={data.check} now={now} />
              <HubFreshness />
            </div>
            {data.check.valid && !noInventory ? (
              <SyncStrip canWrite={isRoot} />
            ) : null}
          </>
        ) : undefined
      }
      tabs={
        tabs.length > 1 ? (
          <TabStrip
            tabs={tabs}
            active={current?.id ?? ''}
            onSelect={setTab}
            badges={{ drift: summary.data?.drift ?? 0 }}
          />
        ) : undefined
      }
      width="wide"
    >
      {!isRoot ? (
        <Badge variant="muted" className="w-fit">
          {t('rootOnly')}
        </Badge>
      ) : null}
      {isRoot && data ? (
        <CloudflareAccounts tokenUrl={data.help.token_url} />
      ) : null}
      {hub.isPending ? (
        <TableSkeleton columnCount={3} />
      ) : unavailable ? (
        <EmptyState
          icon={icon}
          title={t('unavailableTitle')}
          description={t('unavailableBody')}
        />
      ) : hub.isError ? (
        <EmptyState
          kind="error"
          icon={icon}
          title={t('error')}
          description={hub.error.message}
        />
      ) : current && Active && data ? (
        <div
          role={tabs.length > 1 ? 'tabpanel' : undefined}
          id={panelId(current.id)}
          aria-labelledby={tabs.length > 1 ? tabId(current.id) : undefined}
        >
          <Suspense fallback={<TableSkeleton columnCount={3} />}>
            <Active
              hub={data}
              canWrite={isRoot}
              onSelectTab={selectTab}
              focus={focus}
            />
          </Suspense>
        </div>
      ) : null}
    </PageTemplate>
  )
}

// ref: 639f24b39040
