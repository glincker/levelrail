import { lazy, Suspense, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  PlugGlassIcon,
  TriangleAlertGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import { DeleteBackupTargetDialog } from './DeleteBackupTargetDialog'
import { PROVIDER_LABEL } from './backupTargetProvider'
import { BackupProviderTile } from './BackupProviderTile'
import {
  BorrowedKeyBadge,
  SetOwnKeysButton,
  UseSavedKeyButton,
} from './BackupTargetOwnKeys'
import {
  DumpEncryptionBadge,
  EnableDumpEncryptionButton,
} from './BackupTargetEncryption'
import {
  IncrementalBadge,
  IncrementalToggleButton,
} from './BackupTargetIncremental'
import {
  useDrillBackupTarget,
  useTestBackupTarget,
  type BackupTargetDrillReport,
} from '../queries/backupTargets'
import type { BackupTarget } from '../types/backupTarget'
import { labelOf } from '@/lib/labelOf'
import { formatDateTime } from '@/lib/formatDate'

const TargetRecoverPanel = lazy(() =>
  import('./backups/TargetRecoverPanel').then((m) => ({
    default: m.TargetRecoverPanel,
  })),
)

const TargetStorageDialog = lazy(() =>
  import('./backups/TargetStorageDialog').then((m) => ({
    default: m.TargetStorageDialog,
  })),
)

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

// Mirrors RegistryCredentialTable.tsx's own TestButton exactly: same
// loading/success/failure states, same toast pattern, for the
// identical "verify a stored credential by actually using it, once, on
// demand" action against a different resource.
function TestButton({
  target,
  onPassed,
  onFailed,
}: {
  target: BackupTarget
  onPassed: () => void
  onFailed: () => void
}) {
  const { t } = useTranslation('settings')
  const testTarget = useTestBackupTarget()
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={testTarget.isPending}
      onClick={() => {
        testTarget.mutate(target.id, {
          onSuccess: () => {
            onPassed()
            toast.add({
              title: t('backupTargetsPage.table.testOk', {
                name: target.name,
              }),
              type: 'success',
            })
          },
          onError: (error) => {
            onFailed()
            toast.add({
              title: t('backupTargetsPage.table.testFailed', {
                name: target.name,
              }),
              description: error.message,
              type: 'error',
            })
          },
        })
      }}
    >
      <PlugGlassIcon className="size-5" aria-hidden="true" />
      {testTarget.isPending
        ? t('backupTargetsPage.table.testing')
        : t('backupTargetsPage.table.test')}
    </Button>
  )
}

// Runs the upload, read back and delete drill. The report goes to the caller
// so a delete warning stays on screen after the toast is gone.
function DrillButton({
  target,
  onReport,
}: {
  target: BackupTarget
  onReport: (report: BackupTargetDrillReport) => void
}) {
  const { t } = useTranslation('settings')
  const drill = useDrillBackupTarget()
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={drill.isPending}
      onClick={() => {
        drill.mutate(target.id, {
          onSuccess: (rep) => {
            const name = target.name
            onReport(rep)
            if (!rep.ok) {
              toast.add({
                title: t('backupTargetsPage.table.drillFailed', { name }),
                description: rep.error,
                type: 'error',
              })
              return
            }
            toast.add({
              title: t('backupTargetsPage.table.drillOk', { name }),
              description: rep.delete_allowed
                ? undefined
                : t('backupTargetsPage.table.drillDeleteDenied'),
              type: 'success',
            })
          },
          onError: (error) => {
            toast.add({
              title: t('backupTargetsPage.table.drillFailed', {
                name: target.name,
              }),
              description: error.message,
              type: 'error',
            })
          },
        })
      }}
    >
      <UploadGlassIcon className="size-5" aria-hidden="true" />
      {drill.isPending
        ? t('backupTargetsPage.table.drilling')
        : t('backupTargetsPage.table.drill')}
    </Button>
  )
}

// Only the destination itself: bucket, provider, region/endpoint,
// connected date. No column for backup runs or last-backup status,
// since GET /api/v1/backup-targets carries none of that (nothing writes
// backup history yet, see queries/backupTargets.ts's own header
// comment), rather than a column that would just be permanently empty.
export function BackupTargetTable({
  targets,
  action,
}: {
  targets: BackupTarget[]
  action?: ReactNode
}) {
  const { t } = useTranslation('settings')
  const [reports, setReports] = useState<
    Record<string, BackupTargetDrillReport>
  >({})
  const [storageFor, setStorageFor] = useState<BackupTarget | null>(null)
  // Set by a new key or a passed test; each bump checks that target again.
  const [checks, setChecks] = useState<Record<string, number>>({})
  const check = (id: string) => {
    setChecks((prev) => ({ ...prev, [id]: (prev[id] ?? 0) + 1 }))
  }
  // Closing the panel here would end a run in it, so it checks again and says why it cannot start.
  const recheck = (id: string) => {
    setChecks((prev) => {
      const count = prev[id] ?? 0
      return count > 0 ? { ...prev, [id]: count + 1 } : prev
    })
  }
  if (targets.length === 0) {
    return (
      <EmptyState
        className="gap-2 border-0 bg-transparent py-4"
        icon={<UploadGlassIcon className="size-6" />}
        title={t('backupTargetsPage.empty.title')}
        description={t('backupTargetsPage.empty.body')}
        action={action}
      />
    )
  }

  const columns: ResponsiveColumn<BackupTarget>[] = [
    {
      id: 'name',
      primary: true,
      header: t('backupTargetsPage.table.name'),
      cell: (target) => (
        <div className="flex min-w-0 flex-col items-start gap-1">
          <span className="font-medium text-foreground">{target.name}</span>
          <BorrowedKeyBadge target={target} targets={targets} />
        </div>
      ),
    },
    {
      id: 'provider',
      header: t('backupTargetsPage.table.provider'),
      priority: 2,
      cell: (target) => (
        <Badge variant="outline" className="gap-1.5">
          <BackupProviderTile
            provider={target.provider}
            endpoint={target.endpoint}
            label={labelOf(PROVIDER_LABEL, target.provider)}
          />
          {labelOf(PROVIDER_LABEL, target.provider)}
        </Badge>
      ),
    },
    {
      id: 'bucket',
      header: t('backupTargetsPage.table.bucket'),
      cell: (target) => (
        <span className="text-muted-foreground">{target.bucket}</span>
      ),
    },
    {
      id: 'encryption',
      header: t('backupTargetsPage.table.encryption'),
      priority: 2,
      cell: (target) => <DumpEncryptionBadge target={target} />,
    },
    {
      id: 'incremental',
      header: t('backupTargetsPage.table.incremental'),
      priority: 2,
      cell: (target) => <IncrementalBadge target={target} />,
    },
    {
      id: 'location',
      header: t('backupTargetsPage.table.region'),
      priority: 3,
      cell: (target) =>
        target.region || target.endpoint ? (
          <div className="flex flex-col gap-0.5 text-muted-foreground">
            {target.region ? <span>{target.region}</span> : null}
            {target.endpoint ? (
              <span className="text-xs break-all">{target.endpoint}</span>
            ) : null}
          </div>
        ) : (
          <span className="text-muted-foreground">-</span>
        ),
    },
    {
      id: 'connected',
      header: t('backupTargetsPage.table.connected'),
      priority: 3,
      cell: (target) => (
        <span className="text-muted-foreground">
          {formatDate(target.created_at)}
        </span>
      ),
    },
  ]

  const deletable = targets.filter((tg) => reports[tg.id]?.delete_allowed)

  const table = (
    <ResponsiveTable
      rows={targets}
      columns={columns}
      getRowId={(target) => target.id}
      ariaLabel={t('backupTargetsPage.table.label')}
      renderActions={(target) => (
        <div className="flex flex-wrap items-center justify-end gap-2">
          <EnableDumpEncryptionButton target={target} />
          <IncrementalToggleButton target={target} />
          <SetOwnKeysButton
            target={target}
            onSaved={() => {
              check(target.id)
            }}
          />
          <UseSavedKeyButton
            target={target}
            onSaved={() => {
              check(target.id)
            }}
          />
          <TestButton
            target={target}
            onPassed={() => {
              check(target.id)
            }}
            onFailed={() => {
              recheck(target.id)
            }}
          />
          <DrillButton
            target={target}
            onReport={(report) =>
              setReports((prev) => ({ ...prev, [target.id]: report }))
            }
          />
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => setStorageFor(target)}
          >
            {t('backupTargetsPage.table.storage')}
          </Button>
          <DeleteBackupTargetDialog target={target} />
        </div>
      )}
    />
  )

  return (
    <div className="space-y-3">
      {table}
      {storageFor ? (
        <Suspense fallback={null}>
          <TargetStorageDialog
            target={storageFor}
            onClose={() => setStorageFor(null)}
          />
        </Suspense>
      ) : null}
      {targets.map((tg) =>
        checks[tg.id] ? (
          <Suspense key={tg.id} fallback={null}>
            <TargetRecoverPanel target={tg} token={checks[tg.id] ?? 0} />
          </Suspense>
        ) : null,
      )}
      <div aria-live="polite" className="space-y-2">
        {deletable.map((tg) => (
          <Alert key={tg.id}>
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
              aria-hidden="true"
            />
            <AlertTitle>
              {t('backupTargetsPage.table.drillDeleteAllowedTitle', {
                name: tg.name,
              })}
            </AlertTitle>
            <AlertDescription>
              {t('backupTargetsPage.table.drillDeleteAllowed')}
            </AlertDescription>
          </Alert>
        ))}
      </div>
    </div>
  )
}
