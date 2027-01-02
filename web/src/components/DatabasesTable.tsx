import { copyText } from '@/lib/clipboard'
import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArchiveGlassIcon,
  CopyGlassIcon,
  ExternalLinkGlassIcon,
  PlayGlassIcon,
  RefreshCwGlassIcon,
  RestoreGlassIcon,
  ScrollGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import type { ActionMenuItem } from '@/components/kit'
import { Checkbox } from '@/components/ui/checkbox'
import { DataTableCard } from '@/components/ui/data-table-card'
import { toast } from '@/components/ui/toast'
import { SortHeader } from '@/components/ui/sort-header'
import {
  sortDatabases,
  type DatabaseSort,
  type DatabaseSortKey,
} from '@/lib/databaseSort'
import { ariaSortFor, nextSort } from '@/lib/tableSort'
import { engineHasBackups } from '@/lib/databaseCatalog'
import { defaultConnectUser } from '@/lib/databaseConnect'
import { databaseHealth } from '@/lib/databaseHealth'
import { buildSnippets } from '@/lib/databaseSnippets'
import { apiRequest } from '../lib/apiRequest'
import { databaseAccessKeys } from '../queries/databaseAccess'
import { triggerBackup } from '../queries/backupHistory'
import { useRetryProvision } from '../queries/databaseProvision'
import { invalidateOneDatabase, useStartDatabase } from '../queries/databases'
import type { DatabaseNetwork } from '../types/databaseAccess'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  ROW_LINK_OVERLAY,
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import type { DatabaseListEntry } from '../types/databaseDetail'
import { StatusLabel } from './AppRow'
import { BrandTile } from './BrandLogoBadge'
import { BackUpAllDatabases } from './databases/BackUpAllDatabases'
import { DatabaseLocationBadge } from './DatabaseLocationBadge'
import { DatabaseSizeTrend } from './databases/DatabaseSizeTrend'
import { ManagedByStackTag } from './stacks/ManagedByStackNotice'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ConnectDrawer } from './databases/ConnectDrawer'

const BackupCell = lazy(() => import('./databases/daily/BackupCell'))

const MIB = 1024 * 1024
const GIB = 1024 * MIB
const DEFAULT_PAGE_SIZE = 50

function pageSize(): number {
  const raw = Number(
    import.meta.env.VITE_DATABASES_PAGE_SIZE ?? DEFAULT_PAGE_SIZE,
  )
  return Number.isInteger(raw) && raw > 0 ? raw : DEFAULT_PAGE_SIZE
}

const fetchNetwork = (name: string) =>
  apiRequest<DatabaseNetwork>(
    `/api/v1/databases/${encodeURIComponent(name)}/network`,
    { fallbackMessage: 'network failed' },
  )

function toastError(err: unknown) {
  toast.add({
    title: err instanceof Error ? err.message : String(err),
    type: 'error',
  })
}

// The retry hook is bound to one name, so each requested retry mounts its own
// runner. mutateAsync keeps the toasts through a StrictMode resubscribe.
function RetrySetup({
  name,
  onDone,
}: {
  name: string
  onDone: (name: string) => void
}) {
  const { t } = useTranslation('databases')
  const queryClient = useQueryClient()
  const { mutateAsync } = useRetryProvision(name)
  const sent = useRef(false)
  useEffect(() => {
    if (sent.current) return
    sent.current = true
    mutateAsync({})
      .then(() => {
        toast.add({
          title: t('rowActions.retryStarted', { name }),
          type: 'success',
        })
        void invalidateOneDatabase(queryClient, name)
      }, toastError)
      .finally(() => {
        onDone(name)
      })
  }, [mutateAsync, name, onDone, queryClient, t])
  return null
}

// Row menu mirrors the apps list. The copied URI carries a password
// placeholder, never the secret, so it is safe to paste anywhere.
function useRowActions(onRetry: (name: string) => void) {
  const { t } = useTranslation('databases')
  const { t: td } = useTranslation('dbDaily')
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { mutateAsync: start } = useStartDatabase()
  return (db: DatabaseListEntry): ActionMenuItem[] => {
    const managed = !db.external && !db.provision_state
    // The list carries no conditions; asleep and stopped do not need them.
    const { action } = databaseHealth(db, [])
    const resume: ActionMenuItem[] =
      managed && (action === 'start' || action === 'wake')
        ? [
            {
              id: action,
              label: t(`rowActions.${action}`),
              icon: <PlayGlassIcon size="1.4em" />,
              onSelect: () => {
                start(db.name).then(() => {
                  toast.add({
                    title: t('detail.startToast', { name: db.name }),
                    type: 'success',
                  })
                }, toastError)
              },
            },
          ]
        : []
    const retry: ActionMenuItem[] =
      db.provision_state === 'failed'
        ? [
            {
              id: 'retrySetup',
              label: t('rowActions.retrySetup'),
              icon: <RefreshCwGlassIcon size="1.4em" />,
              onSelect: () => {
                onRetry(db.name)
              },
            },
          ]
        : []
    return [
      {
        id: 'open',
        label: t('rowActions.open'),
        icon: <ExternalLinkGlassIcon size="1.4em" />,
        onSelect: () => {
          void navigate({ to: '/databases/$name', params: { name: db.name } })
        },
      },
      ...resume,
      ...retry,
      {
        id: 'logs',
        label: td('row.logs'),
        icon: <ScrollGlassIcon size="1.4em" />,
        disabled: !managed,
        onSelect: () => {
          void navigate({
            to: '/databases/$name/logs',
            params: { name: db.name },
          })
        },
      },
      {
        id: 'connectApp',
        label: td('row.connectApp'),
        icon: <UploadGlassIcon size="1.4em" />,
        disabled: !managed,
        onSelect: () => {
          void navigate({
            to: '/databases/$name/overview',
            params: { name: db.name },
            hash: 'connect-app',
          })
        },
      },
      {
        id: 'backups',
        label: td('row.backups'),
        icon: <RestoreGlassIcon size="1.4em" />,
        disabled: !managed || !engineHasBackups(db.engine),
        onSelect: () => {
          void navigate({
            to: '/databases/$name/overview',
            params: { name: db.name },
            hash: 'backups',
          })
        },
      },
      {
        id: 'backup',
        label: t('detail.backupNow'),
        icon: <ArchiveGlassIcon size="1.4em" />,
        disabled: !managed || !db.backup_target_id,
        description: db.backup_target_id
          ? undefined
          : t('rowActions.noBackupTarget'),
        onSelect: () => {
          triggerBackup(db.name, { target_id: db.backup_target_id ?? '' }).then(
            () => {
              toast.add({
                title: t('detail.backupStarted', { name: db.name }),
                type: 'success',
              })
            },
            (err: unknown) => {
              toast.add({
                title: err instanceof Error ? err.message : String(err),
                type: 'error',
              })
            },
          )
        },
      },
      {
        id: 'copy',
        label: t('rowActions.copyConnection'),
        icon: <CopyGlassIcon size="1.4em" />,
        disabled: !managed,
        onSelect: () => {
          queryClient
            .fetchQuery({
              queryKey: databaseAccessKeys.network(db.name),
              queryFn: () => fetchNetwork(db.name),
              staleTime: 10_000,
            })
            .then((net) => {
              const uri = buildSnippets({
                engine: db.engine,
                host: net.internal.host,
                port: net.internal.port,
                user: defaultConnectUser(db.engine),
                database: db.engine === 'postgres' ? 'postgres' : '',
                tls: net.tls.enabled,
                revealPlaceholder: true,
              }).uri
              return copyText(uri, undefined, { title: t('rowActions.copied') })
            })
            .catch((err: unknown) => {
              toast.add({
                title: err instanceof Error ? err.message : String(err),
                type: 'error',
              })
            })
        },
      },
    ]
  }
}

export function DatabasesTable({
  databases,
  selected,
  onSelect,
  onSelectAll,
}: {
  databases: readonly DatabaseListEntry[]
  selected?: readonly string[]
  onSelect?: (name: string, checked: boolean) => void
  onSelectAll?: (checked: boolean) => void
}) {
  const { t } = useTranslation('databases')
  const [shown, setShown] = useState(pageSize)
  const [retrying, setRetrying] = useState<readonly string[]>([])
  const rowActions = useRowActions((name) => {
    setRetrying((cur) => (cur.includes(name) ? cur : [...cur, name]))
  })
  const retryDone = useCallback((name: string) => {
    setRetrying((cur) => cur.filter((n) => n !== name))
  }, [])
  const [sort, setSort] = useState<DatabaseSort | null>(null)
  const sorted = useMemo(
    () => sortDatabases(databases, sort),
    [databases, sort],
  )
  const columns = useMemo<ResponsiveColumn<DatabaseListEntry>[]>(() => {
    const sortHeader = (key: DatabaseSortKey, label: string) => (
      <SortHeader
        label={label}
        dir={sort?.key === key ? sort.dir : null}
        onSort={() => {
          setSort((current) => nextSort(current, key))
        }}
      />
    )
    return [
      {
        id: 'name',
        primary: true,
        header: (
          <span className="flex items-center gap-3">
            {sortHeader('name', t('list.colName'))}
            {sortHeader('status', t('list.colStatus'))}
          </span>
        ),
        ariaSort: ariaSortFor(sort, 'name', 'status'),
        cell: (db) => (
          <span className="flex min-w-0 flex-col gap-1">
            <Link
              to="/databases/$name"
              params={{ name: db.name }}
              className={`truncate text-sm font-medium text-foreground ${ROW_LINK_OVERLAY}`}
            >
              {db.name}
            </Link>
            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <StatusLabel status={db.status} />
              {db.external ? (
                <Badge
                  variant="outline"
                  className="px-1.5 py-0"
                  title={t('external.badgeHint')}
                >
                  {t('external.badge')}
                </Badge>
              ) : null}
              <ManagedByStackTag stack={db.managed_by_stack} />
              {db.provision_state ? null : (
                <span className="relative z-10">
                  <ConnectDrawer database={db} />
                </span>
              )}
            </span>
          </span>
        ),
      },
      {
        id: 'engine',
        header: sortHeader('engine', t('list.colEngine')),
        cardLabel: t('list.colEngine'),
        ariaSort: ariaSortFor(sort, 'engine'),
        priority: 2,
        width: 'w-40',
        cell: (db) => (
          <span className="flex min-w-0 flex-col">
            <span className="text-xs font-medium text-foreground capitalize">
              {db.engine}
            </span>
            <TruncatedText
              as="span"
              text={
                db.external
                  ? `${db.external.host}:${db.external.port}`
                  : db.version
              }
              className="truncate font-mono text-xs text-muted-foreground"
            />
          </span>
        ),
      },
      {
        id: 'size',
        header: sortHeader('size', t('list.colSize')),
        cardLabel: t('list.colSize'),
        ariaSort: ariaSortFor(sort, 'size'),
        priority: 3,
        width: 'w-28',
        cell: (db) => {
          const bytes = db.resources?.memory_bytes ?? 0
          if (bytes <= 0) {
            return (
              <span className="text-xs text-muted-foreground">
                {t('list.sizeShared')}
              </span>
            )
          }
          const label =
            bytes >= GIB
              ? t('list.sizeGb', { value: Number((bytes / GIB).toFixed(1)) })
              : t('list.sizeMb', { value: Math.round(bytes / MIB) })
          return <span className="font-mono text-xs">{label}</span>
        },
      },
      {
        id: 'data',
        header: t('list.colData'),
        priority: 3,
        width: 'w-36',
        cell: (db) => <DatabaseSizeTrend database={db} />,
      },
      {
        id: 'backups',
        header: t('list.colBackups'),
        priority: 3,
        width: 'w-40',
        cell: (db) => (
          <Suspense fallback={null}>
            <BackupCell database={db} />
          </Suspense>
        ),
      },
      {
        id: 'node',
        header: t('list.colLocation'),
        priority: 2,
        width: 'w-48',
        cell: (db) => <DatabaseLocationBadge database={db} />,
      },
    ]
  }, [t, sort])
  const visible = sorted.slice(0, shown)
  const selectedCount = databases.filter((db) =>
    selected?.includes(db.name),
  ).length
  return (
    <DataTableCard title={t('list.cardTitle')} titleHidden>
      <BackUpAllDatabases databases={databases} />
      <ResponsiveTable
        flush
        rows={visible}
        columns={columns}
        getRowId={(db) => db.name}
        ariaLabel={t('list.tableLabel')}
        leading={{
          width: onSelect ? 'w-24 min-w-24' : 'w-16 min-w-16',
          header: onSelectAll ? (
            <Checkbox
              checked={selectedCount > 0 && selectedCount === databases.length}
              indeterminate={
                selectedCount > 0 && selectedCount < databases.length
              }
              aria-label={t('bulk.selectAll', { count: databases.length })}
              onCheckedChange={onSelectAll}
            />
          ) : (
            <span className="sr-only">{t('list.colEngine')}</span>
          ),
          cell: (db) => (
            <span className="relative z-10 flex items-center gap-3">
              {onSelect ? (
                <Checkbox
                  checked={selected?.includes(db.name) ?? false}
                  aria-label={t('bulk.selectOne', { name: db.name })}
                  onCheckedChange={(checked) => {
                    onSelect(db.name, checked)
                  }}
                />
              ) : null}
              <BrandTile name={db.engine} label={db.engine} size="sm" />
            </span>
          ),
        }}
        actions={rowActions}
        actionsLabel={(db) => t('rowActions.label', { name: db.name })}
      />
      {retrying.map((name) => (
        <RetrySetup key={name} name={name} onDone={retryDone} />
      ))}
      {visible.length < databases.length ? (
        <div className="flex items-center justify-between gap-3 border-t border-border p-(--card-spacing) text-sm text-muted-foreground">
          <span>
            {t('list.showing', {
              shown: visible.length,
              total: databases.length,
            })}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              setShown((n) => n + pageSize())
            }}
          >
            {t('list.showMore')}
          </Button>
        </div>
      ) : null}
    </DataTableCard>
  )
}
