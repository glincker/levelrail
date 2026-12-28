import { useState } from 'react'
import {
  CircleAlertGlassIcon,
  BoxGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useIsRoot } from '@/hooks/useIsRoot'
import { formatBytes } from '@/lib/format'
import { formatDateTime } from '@/lib/formatDate'
import {
  isOwnedVolume,
  useDeleteSystemVolume,
  useSystemVolumes,
  type SystemVolume,
} from '@/queries/systemVolumes'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { VolumeSnapshots } from '@/components/VolumeSnapshots'
import { VolumeUsers } from './VolumeUsers'

export function VolumeDeleteDialog({
  volume,
  onClose,
}: {
  volume: SystemVolume | null
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('containerManager')
  const del = useDeleteSystemVolume()
  const owned = volume ? isOwnedVolume(volume) : false

  function close() {
    del.reset()
    onClose()
  }

  return (
    <ConfirmDialog
      open={volume !== null}
      onOpenChange={(open) => {
        if (!open) close()
      }}
      title={t('volumes.deleteTitle', { name: volume?.name ?? '' })}
      description={
        owned
          ? t('volumes.deleteOwned', { owner: volume?.owner ?? '' })
          : t('volumes.deleteFree')
      }
      confirmLabel={t('volumes.delete')}
      pendingLabel={t('volumes.deleting')}
      tone="destructive"
      requireTyped={owned ? volume?.name : undefined}
      pending={del.isPending}
      error={del.isError ? del.error.message : null}
      onConfirm={() => {
        if (!volume) return
        const name = volume.name
        del.mutate(
          { name, force: owned },
          {
            onSuccess: () => {
              toast.add({
                title: t('volumes.deleted', { name }),
                type: 'success',
              })
              close()
            },
          },
        )
      }}
    >
      {volume ? <VolumeUsers volume={volume} /> : null}
    </ConfirmDialog>
  )
}

function VolumeDrawer({
  volume,
  onClose,
  onDelete,
  canDelete,
}: {
  volume: SystemVolume | null
  onClose: () => void
  onDelete: (v: SystemVolume) => void
  canDelete: boolean
}) {
  const t = useUntypedNamespaceT('containerManager')
  return (
    <Sheet
      open={volume !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent className="overflow-y-auto sm:max-w-md">
        {volume ? (
          <>
            <SheetHeader>
              <SheetTitle className="font-mono">{volume.name}</SheetTitle>
              <SheetDescription>{t('volumes.inspectHint')}</SheetDescription>
            </SheetHeader>
            <SheetBody>
              <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                <dt className="text-muted-foreground">{t('volumes.size')}</dt>
                <dd>
                  {volume.size_bytes === undefined
                    ? t('volumes.sizeUnknown')
                    : formatBytes(volume.size_bytes)}
                </dd>
                <dt className="text-muted-foreground">{t('volumes.owner')}</dt>
                <dd>{volume.owner || t('volumes.noOwner')}</dd>
                <dt className="text-muted-foreground">
                  {t('volumes.mounted')}
                </dt>
                <dd>{volume.mounted ? t('volumes.yes') : t('volumes.no')}</dd>
                <dt className="text-muted-foreground">{t('volumes.usedBy')}</dt>
                <dd>{volume.used_by?.join(', ') || '-'}</dd>
                <dt className="text-muted-foreground">
                  {t('volumes.created')}
                </dt>
                <dd>
                  {volume.created_at ? formatDateTime(volume.created_at) : '-'}
                </dd>
              </dl>
              <div className="mt-3">
                <VolumeUsers volume={volume} />
              </div>
              {volume.protected ? (
                <Alert className="mt-3">
                  <AlertDescription>{t('volumes.protected')}</AlertDescription>
                </Alert>
              ) : null}
              {volume.mounted ? (
                <Alert className="mt-3">
                  <AlertDescription>
                    {t('volumes.mountedRefusal')}
                  </AlertDescription>
                </Alert>
              ) : null}
            </SheetBody>
            {canDelete ? (
              <SheetFooter>
                <Button
                  type="button"
                  variant="destructive"
                  disabled={volume.mounted || volume.protected}
                  onClick={() => onDelete(volume)}
                >
                  <TrashGlassIcon size="1.4em" />
                  {t('volumes.delete')}
                </Button>
              </SheetFooter>
            ) : null}
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  )
}

export function VolumesPanel() {
  const t = useUntypedNamespaceT('containerManager')
  const isRoot = useIsRoot()
  const { data, isLoading, isError, error } = useSystemVolumes()
  const [inspect, setInspect] = useState<SystemVolume | null>(null)
  const [removing, setRemoving] = useState<SystemVolume | null>(null)

  const columns: ResponsiveColumn<SystemVolume>[] = [
    {
      id: 'name',
      header: t('volumes.name'),
      primary: true,
      cell: (v) => (
        <span className="block truncate font-medium">
          <ClipReveal text={v.name} />
          {v.name}
        </span>
      ),
    },
    {
      id: 'size',
      header: t('volumes.size'),
      width: 'w-24',
      cell: (v) =>
        v.size_bytes === undefined ? '-' : formatBytes(v.size_bytes),
    },
    {
      id: 'mounted',
      header: t('volumes.mounted'),
      width: 'w-28',
      cell: (v) => (
        <Badge variant={v.mounted ? 'success' : 'muted'}>
          {v.mounted ? t('volumes.mountedYes') : t('volumes.mountedNo')}
        </Badge>
      ),
    },
    {
      id: 'used_by',
      header: t('volumes.usedBy'),
      priority: 2,
      cell: (v) => (
        <TruncatedText
          as="span"
          text={v.used_by?.join(', ') || v.owner || '-'}
          className="block truncate text-muted-foreground"
        />
      ),
    },
  ]

  if (isLoading) return <ListSkeleton rows={4} />
  if (isError) {
    return (
      <Alert variant="destructive">
        <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
        <AlertDescription>{error.message}</AlertDescription>
      </Alert>
    )
  }
  if (!data || data.length === 0) {
    return (
      <EmptyState
        icon={<BoxGlassIcon className="size-6" />}
        className="gap-2 border-0 bg-transparent py-4"
        title={t('volumes.emptyTitle')}
        description={t('volumes.emptyDescription')}
      />
    )
  }
  return (
    <>
      <ResponsiveTable
        rows={data}
        columns={columns}
        getRowId={(v) => v.name}
        ariaLabel={t('volumes.title')}
        onRowClick={setInspect}
        actions={
          isRoot
            ? (v) => [
                {
                  id: 'inspect',
                  label: t('volumes.inspect'),
                  onSelect: () => setInspect(v),
                },
                {
                  id: 'delete',
                  label: t('volumes.delete'),
                  tone: 'danger',
                  disabled: v.mounted || v.protected,
                  onSelect: () => setRemoving(v),
                },
              ]
            : undefined
        }
        actionsLabel={(v) => t('volumes.actionsFor', { name: v.name })}
      />
      <VolumeDrawer
        volume={inspect}
        onClose={() => setInspect(null)}
        canDelete={isRoot}
        onDelete={(v) => {
          setInspect(null)
          setRemoving(v)
        }}
      />
      <VolumeDeleteDialog volume={removing} onClose={() => setRemoving(null)} />
      {isRoot ? <VolumeSnapshots /> : null}
    </>
  )
}

// ref: 915acfe651db
