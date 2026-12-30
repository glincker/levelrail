import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PackageGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useAddonIndex,
  useAddons,
  useInstallAddon,
  useRefreshAddonIndex,
  useRollbackAddon,
} from '../../queries/addons'
import { LoadError } from '../LoadError'
import { InstallAddonDialog } from './InstallAddonDialog'

/** AddonsCard lists installed packs and, for root, installs, refreshes and rolls back. */
export function AddonsCard() {
  const { t } = useTranslation('addons')
  const list = useAddons()
  const { data, isLoading } = list
  const isRoot = useIsRoot()
  const on = Array.isArray(data)
  const index = useAddonIndex(on)
  const refresh = useRefreshAddonIndex()
  const install = useInstallAddon()
  const rollback = useRollbackAddon()
  const [fileOpen, setFileOpen] = useState(false)
  const [rollbackId, setRollbackId] = useState<string | null>(null)

  if (isLoading) return <TableSkeleton columnCount={3} rowCount={3} />
  if (list.isError && data === undefined) {
    return (
      <LoadError
        error={list.error}
        onRetry={() => {
          void list.refetch()
        }}
      />
    )
  }
  if (data === null || data === undefined) {
    return (
      <EmptyState
        kind="no-results"
        icon={<PackageGlassIcon size="1.4em" aria-hidden="true" />}
        title={t('unavailable.title')}
        description={t('unavailable.description')}
      />
    )
  }

  const offered = (index.data?.addons ?? []).filter((a) => !a.installed)
  const updates = new Map(
    offered
      .filter((a) => a.installed_version && !a.revoked)
      .map((a) => [`${a.kind}:${a.id}`, a.version]),
  )
  const error =
    refresh.error?.message ??
    install.error?.message ??
    index.error?.message ??
    index.data?.error

  return (
    <div className="grid gap-4">
      {isRoot ? (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={refresh.isPending}
            onClick={() => {
              install.reset()
              refresh.mutate()
            }}
          >
            {refresh.isPending ? t('actions.refreshing') : t('actions.refresh')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setFileOpen(true)
            }}
          >
            {t('actions.installFile')}
          </Button>
        </div>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm break-words text-destructive">
          {error}
        </p>
      ) : null}
      {data.length === 0 ? (
        <EmptyState
          kind="no-results"
          icon={<PackageGlassIcon size="1.4em" aria-hidden="true" />}
          title={t('empty.title')}
          description={t('empty.description')}
        />
      ) : (
        <Table aria-label={t('tableLabel')}>
          <TableHeader>
            <TableRow>
              <TableHead>{t('columns.id')}</TableHead>
              <TableHead>{t('columns.kind')}</TableHead>
              <TableHead>{t('columns.version')}</TableHead>
              {isRoot ? <TableHead /> : null}
            </TableRow>
          </TableHeader>
          <TableBody>
            {data.map((a) => (
              <TableRow key={`${a.kind}:${a.id}`}>
                <TableCell className="font-mono">{a.id}</TableCell>
                <TableCell>{a.kind}</TableCell>
                <TableCell className="font-mono tabular-nums">
                  {a.version}
                  {updates.has(`${a.kind}:${a.id}`) ? (
                    <span className="ms-2 font-sans text-xs text-primary">
                      {t('updateAvailable', {
                        version: updates.get(`${a.kind}:${a.id}`),
                      })}
                    </span>
                  ) : null}
                </TableCell>
                {isRoot ? (
                  <TableCell className="text-right">
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      aria-label={t('actions.rollbackNamed', { id: a.id })}
                      onClick={() => {
                        rollback.reset()
                        setRollbackId(a.id)
                      }}
                    >
                      {t('actions.rollback')}
                    </Button>
                  </TableCell>
                ) : null}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {offered.length > 0 ? (
        <ul
          aria-label={t('available')}
          className="divide-y divide-border rounded-md border border-border text-sm"
        >
          {offered.map((a) => (
            <li
              key={`${a.kind}:${a.id}`}
              className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2"
            >
              <span className="min-w-0 flex-1">
                <span className="font-mono">{a.id}</span>{' '}
                <span className="font-mono text-xs text-muted-foreground">
                  {a.installed_version
                    ? `${a.installed_version} > ${a.version}`
                    : a.version}
                </span>
                <span className="block text-xs break-words text-muted-foreground">
                  {a.publisher}: {a.summary}
                </span>
              </span>
              {a.revoked ? (
                <span className="text-destructive">{t('revoked')}</span>
              ) : isRoot ? (
                <Button
                  type="button"
                  size="sm"
                  disabled={install.isPending}
                  aria-label={
                    install.isPending && install.variables?.id === a.id
                      ? undefined
                      : t(
                          a.installed_version
                            ? 'actions.updateNamed'
                            : 'actions.installNamed',
                          { id: a.id },
                        )
                  }
                  onClick={() => {
                    install.mutate({ id: a.id, version: a.version })
                  }}
                >
                  {install.isPending && install.variables?.id === a.id
                    ? t('actions.installing')
                    : t(
                        a.installed_version
                          ? 'actions.update'
                          : 'actions.install',
                      )}
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {fileOpen ? (
        <InstallAddonDialog
          onClose={() => {
            setFileOpen(false)
          }}
        />
      ) : null}
      <ConfirmDialog
        open={rollbackId !== null}
        onOpenChange={(open) => {
          if (!open) setRollbackId(null)
        }}
        title={t('rollback.title', { id: rollbackId ?? '' })}
        description={t('rollback.description')}
        confirmLabel={t('actions.rollback')}
        pending={rollback.isPending}
        error={rollback.error?.message}
        onConfirm={() => {
          if (rollbackId) {
            rollback.mutate(rollbackId, {
              onSuccess: () => {
                setRollbackId(null)
              },
            })
          }
        }}
      />
    </div>
  )
}
