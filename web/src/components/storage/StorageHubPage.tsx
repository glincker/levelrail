import { OptionSelect } from '@/components/ui/option-select'
import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BroomGlassIcon, TerminalGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { Skeleton } from '@/components/ui/skeleton'
import { useAbilities } from '@/hooks/useAbilities'
import { DockerHealthCard } from '../images/DockerHealthCard'
import { ImagePrepullCard } from '../images/ImagePrepullCard'
import { ProtectedTagsCard } from '../images/ProtectedTagsCard'
import { SignaturePolicyCard } from '../images/SignaturePolicyCard'
import { UnusedImagesCard } from '../images/UnusedImagesCard'
import { PageTemplate } from '../shell/PageTemplate'
import { useImageInventory } from '../../queries/imageInventory'
import { useNodeListOptional } from '../../queries/nodes'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { POLICY_SETTING_KEYS } from './policyChips'
import { useStorageInventory } from '../../queries/storageInventory'
import { useSystemStatusOptional } from '../../queries/systemStatus'
import { useDiskHistory } from '../../queries/diskHistory'
import { CleanupPlanDrawer } from './CleanupPlanDrawer'
import type { ItemView, StorageFilter } from './itemRows'
import { parseFilter } from './storageTabs'
import { StorageCliDialog } from './StorageCliDialog'
import { StorageDiskBar } from './StorageDiskBar'
import { StorageItemList } from './StorageItemList'
import { StoragePolicyStrip } from './StoragePolicyStrip'
import { StorageTrend } from './StorageTrend'
import { StorageVerdict } from './StorageVerdict'
import { VolumeUsageList } from './VolumeUsageList'
import {
  buildDiskCategories,
  diskHealth,
  safeReclaimableBytes,
} from './storageData'
import { MIN_FORECAST_DAYS } from './trendModel'

// Select has no empty value, so the local server needs a stand-in.
const LOCAL_NODE = 'local'

const StoragePlacesPanel = lazy(() => import('./StoragePlacesPanel'))
const UnsavedAppsSection = lazy(() => import('./UnsavedAppsSection'))
const OutsideImagesCard = lazy(() => import('../images/OutsideImagesCard'))
const LostImagesCard = lazy(() => import('../images/LostImagesCard'))

interface Props {
  /** Raw `filter` search param; unknown values show everything. */
  filter?: string
  view?: string
  drawerOpen: boolean
  onFilterChange: (filter: StorageFilter | null) => void
  onViewChange: (view: ItemView) => void
  onDrawerChange: (open: boolean) => void
}

function SectionError({
  message,
  onRetry,
}: {
  message: string
  onRetry: () => void
}) {
  const { t } = useTranslation(['storage', 'common', 'settingsKit'])
  return (
    <Alert>
      <AlertDescription className="flex flex-wrap items-center gap-3">
        {message}
        <Button variant="outline" size="sm" onClick={onRetry}>
          {t('node.retry')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}

export function StorageHubPage({
  filter,
  view,
  drawerOpen,
  onFilterChange,
  onViewChange,
  onDrawerChange,
}: Props) {
  const { t } = useTranslation(['storage', 'common', 'settingsKit'])
  const [node, setNode] = useState('')
  const [engineOpen, setEngineOpen] = useState(false)
  const { role, can } = useAbilities()
  const nodes = useNodeListOptional().data
  const images = useImageInventory(node)
  const inventory = useStorageInventory(node)
  const status = useSystemStatusOptional()
  const settings = useRuntimeSettings(POLICY_SETTING_KEYS)
  const history = useDiskHistory(30)
  const local = node === ''
  const prepullRef =
    images.data?.images.find((i) => i.in_use && i.tags.length > 0)?.tags[0] ??
    ''
  const active = parseFilter(filter)

  const free = status.data?.data_dir_free_bytes
  const total = status.data?.data_dir_total_bytes
  const measured =
    local && typeof free === 'number' && typeof total === 'number'
  const categories = buildDiskCategories({
    usage: status.data?.docker_disk_usage,
    images: images.data,
    inventory: inventory.data,
    local,
  })
  const engineConnected = status.data?.docker_connected
  const forecast = history.data?.forecast
  const forecastDays =
    forecast && forecast.basis_days >= MIN_FORECAST_DAYS
      ? (forecast.days_until_full_min ?? forecast.days_until_full)
      : null

  const switcher =
    nodes && nodes.length > 0 ? (
      <label className="flex items-center gap-2 text-sm text-muted-foreground">
        {t('node.label')}
        <OptionSelect
          aria-label={t('node.label')}
          value={node || LOCAL_NODE}
          onChange={(next) => {
            setNode(next === LOCAL_NODE ? '' : next)
          }}
          options={[
            { value: LOCAL_NODE, label: t('node.local') },
            ...nodes.map((n) => ({ value: n.id, label: n.name })),
          ]}
        />
      </label>
    ) : null

  const actions = (
    <div className="flex flex-wrap items-center gap-2">
      {switcher}
      <StorageCliDialog
        role={role === 'admin' ? 'admin' : 'viewer'}
        node={node || undefined}
      >
        <Button variant="outline" size="sm">
          <TerminalGlassIcon className="size-4" aria-hidden="true" />
          {t('actions.terminal')}
        </Button>
      </StorageCliDialog>
      <RoleGate ability="root">
        <Button
          size="sm"
          onClick={() => {
            onDrawerChange(true)
          }}
        >
          <BroomGlassIcon className="size-4" aria-hidden="true" />
          {t('actions.review')}
        </Button>
      </RoleGate>
    </div>
  )

  let overview
  if (!local) {
    overview = (
      <p className="text-sm text-muted-foreground">{t('node.partial')}</p>
    )
  } else if (status.isPending) {
    overview = <Skeleton className="h-24 w-full" decorative />
  } else if (!measured) {
    overview = (
      <SectionError
        message={t('errors.status')}
        onRetry={() => {
          void status.refetch()
        }}
      />
    )
  } else {
    overview = (
      <div className="flex flex-col gap-3">
        <StorageVerdict
          freeBytes={free}
          totalBytes={total}
          health={diskHealth({
            freeBytes: free,
            totalBytes: total,
            settings: settings.data?.settings,
          })}
          safeReclaimableBytes={safeReclaimableBytes(categories)}
          forecastDays={forecastDays}
          forecastLatestDays={forecast?.days_until_full_max}
        />
        <StorageDiskBar
          totalBytes={total}
          freeBytes={free}
          categories={categories}
          active={active}
          onSelect={(c) => {
            onFilterChange(c === active ? null : c)
          }}
        />
      </div>
    )
  }

  return (
    <PageTemplate
      title={t('title')}
      description={t('subtitle')}
      width="wide"
      actions={actions}
    >
      <div className="flex flex-col gap-4">
        <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
          <div className="min-w-0">{overview}</div>
          <Suspense fallback={<Skeleton className="h-24 w-full" decorative />}>
            <StoragePlacesPanel />
          </Suspense>
        </div>
        {local ? <StorageTrend /> : null}
        <VolumeUsageList />
        <Suspense fallback={null}>
          <UnsavedAppsSection />
        </Suspense>
        {local ? <StoragePolicyStrip /> : null}
        <StorageItemList
          key={node}
          node={node}
          view={view}
          onViewChange={onViewChange}
          filter={filter}
          onClearFilter={() => {
            onFilterChange(null)
          }}
          buildCacheBytes={
            local
              ? (status.data?.docker_disk_usage?.build_cache_total_bytes ??
                null)
              : null
          }
        />
        {local ? <UnusedImagesCard /> : null}
        {local ? (
          <Suspense fallback={null}>
            <LostImagesCard />
            <OutsideImagesCard />
          </Suspense>
        ) : null}
        {local ? (
          <section
            aria-labelledby="storage-engine-title"
            className="rounded-lg border border-border px-4 py-3"
          >
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-col gap-0.5">
                <h2 id="storage-engine-title" className="text-sm font-medium">
                  {t('engine.title')}
                </h2>
                {typeof engineConnected === 'boolean' ? (
                  <p className="text-sm text-muted-foreground">
                    {engineConnected
                      ? t('common:hubs.connected')
                      : t('common:hubs.notConnected')}
                  </p>
                ) : null}
              </div>
              <Button
                variant="outline"
                size="sm"
                aria-expanded={engineOpen}
                onClick={() => {
                  setEngineOpen((v) => !v)
                }}
              >
                {engineOpen
                  ? t('common:sheet.close')
                  : t('settingsKit:healthPage.action.open')}
              </Button>
            </div>
            {engineOpen ? (
              <div className="mt-3 flex flex-col gap-4">
                <ImagePrepullCard key={prepullRef} defaultRef={prepullRef} />
                <DockerHealthCard
                  canFix={can('root')}
                  onFreeSpace={() => {
                    onDrawerChange(true)
                  }}
                />
                <ProtectedTagsCard />
                {images.data ? (
                  <SignaturePolicyCard mode={images.data.signatures.mode} />
                ) : null}
              </div>
            ) : null}
          </section>
        ) : null}
      </div>
      <CleanupPlanDrawer open={drawerOpen} onOpenChange={onDrawerChange} />
    </PageTemplate>
  )
}
