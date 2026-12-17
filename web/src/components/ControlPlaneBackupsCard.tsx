import { useState } from 'react'
import type { ReactNode } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import {
  BadgeCheckGlassIcon,
  DatabaseGlassIcon,
  DownloadGlassIcon,
  KeyGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { SettingsSection } from './settingsKit/SettingsSection'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { toast } from '@/components/ui/toast'
import { formatAge, formatBytes } from '../lib/format'
import {
  controlPlaneBackupDownloadUrl,
  useControlPlaneBackupStatus,
  useControlPlaneBackups,
  useCreateControlPlaneBackup,
  useDeleteControlPlaneBackup,
  useVerifyControlPlaneBackup,
} from '../queries/controlPlaneBackups'
import type { ControlPlaneBackup } from '../queries/controlPlaneBackups'
import { ControlPlaneDrillButton } from './ControlPlaneDrillButton'
import { ControlPlaneRotationStatus } from './ControlPlaneRotationStatus'

function StatusItem({
  label,
  tone,
  children,
}: {
  label: string
  tone: string
  children: ReactNode
}) {
  return (
    <div className={`min-w-0 rounded-lg px-3 py-2 ${tone}`}>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm break-words text-foreground">{children}</dd>
    </div>
  )
}

// Last scheduler outcome from the live process, so a skipped run for low disk
// or a failed run is visible without reading logs.
function BackupStatusStrip() {
  const { t } = useTranslation('settings')
  const { data: st } = useControlPlaneBackupStatus()
  if (!st) return null
  const none = t('cpBackupStatus.none')
  return (
    <div>
      <h3 className="sr-only">{t('cpBackupStatus.title')}</h3>
      {st.schedule_off ? (
        <p className="mb-2 text-xs text-muted-foreground">
          {t('cpBackupStatus.scheduleOff')}
        </p>
      ) : null}
      <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
        <StatusItem
          label={t('cpBackupStatus.lastOk')}
          tone="bg-tone-success-soft"
        >
          {st.last_ok_at ? formatAge(st.last_ok_at) : t('cpBackupStatus.never')}
        </StatusItem>
        <StatusItem
          label={t('cpBackupStatus.lastSkip')}
          tone="bg-tone-warning-soft"
        >
          {st.last_skip ? (
            <>
              <span className="font-medium">
                {t('cpBackupStatus.lastSkipHint')}
              </span>{' '}
              {formatAge(st.last_skip_at)}
              <span className="block text-xs text-muted-foreground">
                {st.last_skip}
              </span>
            </>
          ) : (
            none
          )}
        </StatusItem>
        <StatusItem
          label={t('cpBackupStatus.lastError')}
          tone="bg-tone-danger-soft"
        >
          {st.last_error ? (
            <>
              {formatAge(st.last_error_at)}
              <span className="block text-xs text-muted-foreground">
                {st.last_error}
              </span>
            </>
          ) : (
            none
          )}
        </StatusItem>
        <StatusItem
          label={t('cpBackupStatus.retention')}
          tone="bg-tone-info-soft"
        >
          {st.retain > 0 ? st.retain : none}
        </StatusItem>
      </dl>
    </div>
  )
}

// The retention count is the live setting, so the footer never quotes a stale default.
function ScheduleFooter() {
  const { t } = useTranslation('settings')
  const { data: st } = useControlPlaneBackupStatus()
  return (
    <p className="text-xs text-muted-foreground">
      {st && st.retain > 0
        ? `${t('cpBackupStatus.footerKept', { retain: st.retain })} `
        : null}
      {t('cpBackupStatus.footer')}
    </p>
  )
}

function VerifiedBadge({ backup }: { backup: ControlPlaneBackup }) {
  const { t } = useTranslation('settingsSections')
  if (backup.verified_at === undefined) {
    return <span> · {t('controlPlaneBackupPage.backup.neverVerified')}</span>
  }
  const ok = backup.verified_ok === true
  return (
    <span className={ok ? undefined : 'text-destructive'}>
      {' · '}
      {ok
        ? t('controlPlaneBackupPage.backup.verified')
        : t('controlPlaneBackupPage.backup.verificationFailed')}{' '}
      {formatAge(backup.verified_at)}
    </span>
  )
}

function BackupRow({
  backup,
  onDelete,
}: {
  backup: ControlPlaneBackup
  onDelete: (name: string) => void
}) {
  const { t } = useTranslation('settingsSections')
  const verify = useVerifyControlPlaneBackup()
  return (
    <div className="flex items-center justify-between gap-3 py-2">
      <div className="min-w-0">
        <p className="truncate font-mono text-sm text-foreground">
          {backup.name}
        </p>
        <p className="text-xs text-muted-foreground">
          {formatBytes(backup.size_bytes)} · {formatAge(backup.created_at)} ·
          {t('controlPlaneBackupPage.backup.sha256')} <span className="font-mono">{backup.sha256.slice(0, 12)}</span>
          <VerifiedBadge backup={backup} />
        </p>
      </div>
      <div className="flex shrink-0 gap-2">
        <Button
          variant="outline"
          size="sm"
          disabled={verify.isPending}
          onClick={() => {
            verify.mutate(backup.name, {
              onSuccess: (r) => {
                const failed = r.checks.filter((c) => !c.ok)
                toast.add(
                  r.ok
                    ? { title: t('controlPlaneBackupPage.backup.verifiedToast'), type: 'success' }
                    : {
                        title: t('controlPlaneBackupPage.backup.verifyFailedToast', {
                          detail: failed.map((c) => c.detail).join('; '),
                        }),
                        type: 'error',
                      },
                )
              },
              onError: (e) => {
                toast.add({ title: e.message, type: 'error' })
              },
            })
          }}
        >
          <BadgeCheckGlassIcon
            className="size-5 text-tone-success"
            aria-hidden="true"
          />
          {verify.isPending
            ? t('controlPlaneBackupPage.backup.verifying')
            : t('controlPlaneBackupPage.backup.verify')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          nativeButton={false}
          render={
            <a href={controlPlaneBackupDownloadUrl(backup.name)} download />
          }
        >
          <DownloadGlassIcon className="size-5" aria-hidden="true" />
          {t('controlPlaneBackupPage.backup.download')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            onDelete(backup.name)
          }}
        >
          <TrashGlassIcon className="size-5" aria-hidden="true" />
          {t('controlPlaneBackupPage.backup.delete')}
        </Button>
      </div>
    </div>
  )
}

function DeleteBackupDialog({
  name,
  onClose,
}: {
  name: string | null
  onClose: () => void
}) {
  const { t } = useTranslation('settingsSections')
  const del = useDeleteControlPlaneBackup()
  return (
    <Dialog
      open={name !== null}
      onOpenChange={(open) => {
        if (!open) {
          del.reset()
          onClose()
        }
      }}
    >
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('controlPlaneBackupPage.backup.deleteTitle')}</DialogTitle>
          <DialogDescription>
            <Trans
              t={t}
              i18nKey="controlPlaneBackupPage.backup.deleteBody"
              values={{ name }}
              components={{ name: <span className="font-mono" /> }}
            />
          </DialogDescription>
        </DialogHeader>
        {del.isError ? (
          <p className="text-sm text-destructive">{del.error.message}</p>
        ) : null}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t('controlPlaneBackupPage.backup.cancel')}
          </Button>
          <Button
            disabled={del.isPending}
            onClick={() => {
              if (name === null) return
              del.mutate(name, {
                onSuccess: () => {
                  toast.add({ title: t('controlPlaneBackupPage.backup.deletedToast'), type: 'success' })
                  onClose()
                },
              })
            }}
          >
            {del.isPending
              ? t('controlPlaneBackupPage.backup.deleting')
              : t('controlPlaneBackupPage.backup.delete')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function ControlPlaneBackupsCard() {
  const { t: ts } = useTranslation('settingsSections')
  const { data: backups, isLoading, isError } = useControlPlaneBackups()
  const create = useCreateControlPlaneBackup()
  const [deleting, setDeleting] = useState<string | null>(null)

  // Root-only endpoint: a 403 (or any list failure) hides the card.
  if (isLoading || isError || !backups) {
    return null
  }

  return (
    <SettingsSection
      id="snapshots"
      icon={<DatabaseGlassIcon size="1.4em" aria-hidden="true" />}
      title={ts('controlPlaneBackupPage.sections.snapshots.title')}
      description={ts('controlPlaneBackupPage.sections.snapshots.description')}
      summary={ts('controlPlaneBackupPage.sections.snapshots.summary', {
        count: backups.length,
      })}
      keywords={ts('controlPlaneBackupPage.sections.snapshots.keywords')}
      persistentActions
      actions={
        <div className="flex flex-wrap gap-2">
          {backups.length > 0 ? <ControlPlaneDrillButton /> : null}
          <Button
            size="sm"
            disabled={create.isPending}
            onClick={() => {
              create.mutate(undefined, {
                onSuccess: (b) => {
                  toast.add({
                    title: ts('controlPlaneBackupPage.backup.createdToast', {
                      name: b.name,
                    }),
                    type: 'success',
                  })
                },
                onError: (e) => {
                  toast.add({ title: e.message, type: 'error' })
                },
              })
            }}
          >
            {create.isPending
              ? ts('controlPlaneBackupPage.backup.backingUp')
              : ts('controlPlaneBackupPage.backup.backUpNow')}
          </Button>
        </div>
      }
    >
      <div className="space-y-3 p-4">
        <BackupStatusStrip />
        <ControlPlaneRotationStatus />
        <Banner
          variant="info"
          icon={<KeyGlassIcon size="1.4em" />}
          title={ts('controlPlaneBackupPage.backup.masterKeyTitle')}
        >
          {ts('controlPlaneBackupPage.backup.masterKeyBody')}
        </Banner>
        {backups.length === 0 ? (
          <p className="py-2 text-sm text-muted-foreground">
            {ts('controlPlaneBackupPage.backup.empty')}
          </p>
        ) : (
          <div className="divide-y divide-border">
            {backups.map((b) => (
              <BackupRow key={b.name} backup={b} onDelete={setDeleting} />
            ))}
          </div>
        )}
        <ScheduleFooter />
      </div>
      <DeleteBackupDialog
        name={deleting}
        onClose={() => {
          setDeleting(null)
        }}
      />
    </SettingsSection>
  )
}
