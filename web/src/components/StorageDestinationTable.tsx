import i18n from 'i18next'
import { formatSize as formatBytes } from '../lib/format'
import { useState, type ReactNode } from 'react'
import {
  PlugGlassIcon,
  ServerGlassIcon,
  TrashGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { useScheduleUsageLine } from './targetUsage'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { toast } from '@/components/ui/toast'
import { BrandTile } from './BrandLogoBadge'
import { LoadError } from './LoadError'
import { STORAGE_PRESET_LABEL } from '../lib/storageProviders'
import { StorageTestResultDialog } from './StorageTestResultDialog'
import { storagePresetBrand } from '../lib/providerBrands'
import {
  logArchivePoliciesQueryOptions,
  useDeleteStorageDestination,
  useTestStorageDestination,
} from '../queries/storage'
import type { StorageDestination, StorageProbeResult } from '../types/storage'

function describeProbe(result: StorageProbeResult): string {
  const steps = result.steps
    .map(
      (s) =>
        `${s.name}: ${s.ok ? i18n.t('settings:storageDestinations.probe.ok') : i18n.t('settings:storageDestinations.probe.failed')}`,
    )
    .join(', ')
  return result.ok
    ? steps
    : `${result.message ?? i18n.t('settings:storageDestinations.probe.failed')} (${steps})`
}

export function TestButton({ dest }: { dest: StorageDestination }) {
  const { t } = useTranslation('settings')
  const test = useTestStorageDestination()
  const [failed, setFailed] = useState<StorageProbeResult | null>(null)
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={test.isPending}
        onClick={() => {
          test.mutate(dest.id, {
            onSuccess: (result) => {
              if (result.ok) {
                toast.add({
                  title: t('storageDestinations.test.passed', {
                    name: dest.name,
                  }),
                  description: describeProbe(result),
                  type: 'success',
                })
                return
              }
              setFailed(result)
            },
            onError: (error) => {
              toast.add({
                title: t('storageDestinations.testFailed', {
                  name: dest.name,
                }),
                description: error.message,
                type: 'error',
              })
            },
          })
        }}
      >
        <PlugGlassIcon className="size-5" aria-hidden="true" />
        {test.isPending
          ? t('storageDestinations.testing')
          : t('storageDestinations.testButton')}
      </Button>
      {failed ? (
        <StorageTestResultDialog
          dest={dest}
          initial={failed}
          open
          onOpenChange={(next) => {
            if (!next) setFailed(null)
          }}
        />
      ) : null}
    </>
  )
}

function DeleteButton({ dest }: { dest: StorageDestination }) {
  const [open, setOpen] = useState(false)
  const del = useDeleteStorageDestination()
  const { t } = useTranslation('settings')
  const { t: tUsage } = useTranslation('storageParts')
  const schedules = useScheduleUsageLine(dest.id, open)
  const policies = useQuery({
    ...logArchivePoliciesQueryOptions(),
    enabled: open,
  })
  const archived = (policies.data ?? [])
    .filter((p) => p.target_id === dest.id)
    .map((p) => p.app_name || tUsage('targetUsage.allApps'))
  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) del.reset()
      }}
      size="sm"
      trigger={
        <DialogTrigger render={<Button variant="destructive" size="sm" />}>
          <TrashGlassIcon className="size-5" aria-hidden="true" />
          {t('storageDestinations.delete')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('storageDestinations.deleteTitle', { name: dest.name })}
          </DialogTitle>
          <DialogDescription>
            {t('storageDestinations.deleteBody')}
          </DialogDescription>
        </ModalHeader>
        <ul className="list-disc space-y-1 pl-5 text-sm">
          <li>{schedules}</li>
          {archived.length > 0 ? (
            <li>
              {tUsage('targetUsage.archives', { names: archived.join(', ') })}
            </li>
          ) : null}
          {policies.isError ? (
            <li>{tUsage('targetUsage.archivesFailed')}</li>
          ) : null}
          {dest.default_for.length > 0 ? (
            <li>
              {tUsage('targetUsage.defaultFor', {
                names: dest.default_for
                  .map((c) => t(`storageDestinations.classes.${c}`))
                  .join(', '),
              })}
            </li>
          ) : null}
        </ul>
        {policies.isError ? (
          <LoadError
            error={policies.error}
            onRetry={() => void policies.refetch()}
          />
        ) : null}
        {del.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {del.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              setOpen(false)
            }}
          >
            {t('storageDestinations.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={del.isPending}
            onClick={() => {
              del.mutate(dest.id, {
                onSuccess: () => {
                  setOpen(false)
                  toast.add({
                    title: t('storageDestinations.disconnected', {
                      name: dest.name,
                    }),
                    type: 'success',
                  })
                },
              })
            }}
          >
            {del.isPending
              ? t('storageDestinations.deleting')
              : t('storageDestinations.delete')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

export function StorageDestinationTable({
  destinations,
  action,
}: {
  destinations: StorageDestination[]
  action?: ReactNode
}) {
  const { t } = useTranslation('settings')
  if (destinations.length === 0) {
    return (
      <EmptyState
        className="py-12"
        icon={<UploadGlassIcon className="size-6" />}
        title={t('storageDestinations.empty.title')}
        description={t('storageDestinations.empty.description')}
        action={action}
      />
    )
  }
  const columns: ResponsiveColumn<StorageDestination>[] = [
    {
      id: 'name',
      primary: true,
      header: t('storageDestinations.columnName'),
      cell: (d) => (
        <span className="font-medium text-foreground">{d.name}</span>
      ),
    },
    {
      id: 'provider',
      header: t('storageDestinations.columnProvider'),
      priority: 2,
      cell: (d) =>
        d.preset === 'agent' ? (
          <Badge variant="outline" className="gap-1.5">
            <ServerGlassIcon className="size-5" aria-hidden="true" />
            {t('storageDestinations.kind.agent')}
          </Badge>
        ) : (
          <Badge variant="outline" className="gap-1.5">
            <BrandTile
              name={storagePresetBrand(d.preset)}
              label={STORAGE_PRESET_LABEL[d.preset]}
              size="xs"
            />
            {STORAGE_PRESET_LABEL[d.preset]}
          </Badge>
        ),
    },
    {
      id: 'bucket',
      header: t('storageDestinations.columnBucket'),
      cell: (d) => (
        <span className="text-muted-foreground">
          {d.kind === 'agent'
            ? t('storageDestinations.kind.agentLocation', {
                node: d.node_id,
                directory: d.directory,
              })
            : d.bucket}
        </span>
      ),
    },
    {
      id: 'location',
      header: t('storageDestinations.columnRegion'),
      priority: 3,
      cell: (d) => (
        <div className="flex flex-col gap-0.5 text-muted-foreground">
          {d.region ? <span>{d.region}</span> : null}
          {d.endpoint ? (
            <span className="text-xs break-all">{d.endpoint}</span>
          ) : null}
          {!d.region && !d.endpoint ? '-' : null}
        </div>
      ),
    },
    {
      id: 'usage',
      header: t('storageDestinations.usage.header'),
      priority: 2,
      cell: (d) => (
        <div className="flex flex-col gap-0.5">
          <span className="text-muted-foreground">
            {d.quota_bytes > 0
              ? t('storageDestinations.usage.ofQuota', {
                  used: formatBytes(d.used_bytes),
                  quota: formatBytes(d.quota_bytes),
                })
              : d.used_bytes > 0
                ? formatBytes(d.used_bytes)
                : t('storageDestinations.usage.none')}
          </span>
          {d.over_quota ? (
            <Badge variant="destructive" className="w-fit">
              {t('storageDestinations.usage.overQuota')}
            </Badge>
          ) : null}
        </div>
      ),
    },
    {
      id: 'cost',
      header: t('storageDestinations.usage.cost'),
      priority: 3,
      cell: (d) => (
        <span className="text-muted-foreground">
          {d.monthly_cost_usd > 0
            ? `$${d.monthly_cost_usd.toFixed(2)}`
            : t('storageDestinations.usage.free')}
        </span>
      ),
    },
    {
      id: 'defaults',
      header: t('storageDestinations.usage.defaultFor'),
      priority: 3,
      cell: (d) =>
        d.default_for.length > 0 ? (
          <div className="flex flex-wrap gap-1">
            {d.default_for.map((c) => (
              <Badge key={c} variant="muted">
                {t(`storageDestinations.classes.${c}`)}
              </Badge>
            ))}
          </div>
        ) : (
          <span className="text-muted-foreground">
            {t('storageDestinations.usage.noDefault')}
          </span>
        ),
    },
    {
      id: 'policies',
      header: t('storageDestinations.columnPolicies'),
      priority: 3,
      cell: (d) => (
        <span className="text-muted-foreground">{d.archive_policies}</span>
      ),
    },
  ]

  return (
    <ResponsiveTable
      rows={destinations}
      columns={columns}
      getRowId={(d) => d.id}
      ariaLabel={t('tables.storageDestinations')}
      renderActions={(d) => (
        <div className="flex flex-wrap items-center justify-end gap-2">
          <TestButton dest={d} />
          <DeleteButton dest={d} />
        </div>
      )}
    />
  )
}
