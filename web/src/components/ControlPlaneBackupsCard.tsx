import { useState } from 'react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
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
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../lib/apiError'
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
import { TruncatedText } from '@/components/ui/TruncatedText'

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
  const { t } = useTranslation('controlPlaneReplica')
  if (backup.verified_at === undefined) {
    return <span> · {t('snapshots.neverVerified')}</span>
  }
  const ok = backup.verified_ok === true
  const age = formatAge(backup.verified_at)
  return (
    <span className={ok ? undefined : 'text-destructive'}>
      {' · '}
      {ok
        ? t('snapshots.verified', { age })
        : t('snapshots.verificationFailed', { age })}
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
  const verify = useVerifyControlPlaneBackup()
  const { t } = useTranslation('controlPlaneReplica')
  return (
    <div className="flex items-center justify-between gap-3 py-2">
      <div className="min-w-0">
        <TruncatedText
          as="p"
          text={backup.name}
          className="truncate font-mono text-sm text-foreground"
        />
        <p className="text-xs text-muted-foreground">
          {formatBytes(backup.size_bytes)} · {formatAge(backup.created_at)} ·
          sha256 <span className="font-mono">{backup.sha256.slice(0, 12)}</span>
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
                    ? {
                        title: t('snapshots.verifiedToast'),
                        type: 'success',
                      }
                    : {
                        title: t('snapshots.verifyFailedToast', {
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
          {verify.isPending ? t('snapshots.verifying') : t('snapshots.verify')}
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
          {t('snapshots.download')}
        </Button>
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            onDelete(backup.name)
          }}
        >
          <TrashGlassIcon className="size-5" aria-hidden="true" />
          {t('snapshots.delete')}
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
  const del = useDeleteControlPlaneBackup()
  const { t } = useTranslation('controlPlaneReplica')
  return (
    <ModalShell
      open={name !== null}
      onOpenChange={(open) => {
        if (!open) {
          del.reset()
          onClose()
        }
      }}
      size="sm"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('snapshots.deleteTitle')}</DialogTitle>
          <DialogDescription className="break-words">
            {t('snapshots.deleteBody', { name: name ?? '' })}
          </DialogDescription>
        </ModalHeader>
        {del.isError ? (
          <p className="text-sm text-destructive">{del.error.message}</p>
        ) : null}
        <ModalFooter>
          <Button variant="outline" onClick={onClose}>
            {t('snapshots.cancel')}
          </Button>
          <Button
            disabled={del.isPending}
            onClick={() => {
              if (name === null) return
              del.mutate(name, {
                onSuccess: () => {
                  toast.add({
                    title: t('snapshots.deleted'),
                    type: 'success',
                  })
                  onClose()
                },
              })
            }}
          >
            {del.isPending ? t('snapshots.deleting') : t('snapshots.delete')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

export function ControlPlaneBackupsCard() {
  const { t: ts } = useTranslation('settingsSections')
  const { t } = useTranslation('common')
  const { t: tr } = useTranslation('controlPlaneReplica')
  const { data: backups, isLoading, error, refetch } = useControlPlaneBackups()
  const create = useCreateControlPlaneBackup()
  const [deleting, setDeleting] = useState<string | null>(null)

  // Root-only endpoint, or backups not configured: nothing to show.
  const hidden =
    error instanceof ApiError && [401, 403, 501].includes(error.status)
  if (error && !hidden && !backups) {
    return (
      <SettingsSection
        id="snapshots"
        icon={<DatabaseGlassIcon size="1.4em" aria-hidden="true" />}
        title={ts('controlPlaneBackupPage.sections.snapshots.title')}
        description={ts(
          'controlPlaneBackupPage.sections.snapshots.description',
        )}
        summary={error.message}
        attention={{ label: error.message }}
        keywords={ts('controlPlaneBackupPage.sections.snapshots.keywords')}
      >
        <div className="flex flex-wrap items-center gap-3 p-4">
          <p role="alert" className="text-sm text-destructive">
            {error.message}
          </p>
          <Button size="sm" variant="outline" onClick={() => void refetch()}>
            {t('actions.retry')}
          </Button>
        </div>
      </SettingsSection>
    )
  }
  if (isLoading || hidden || !backups) {
    return null
  }

  const newest = backups.reduce(
    (max, b) => (b.created_at > max ? b.created_at : max),
    '',
  )
  const countLine = ts('controlPlaneBackupPage.sections.snapshots.summary', {
    count: backups.length,
  })

  return (
    <SettingsSection
      id="snapshots"
      icon={<DatabaseGlassIcon size="1.4em" aria-hidden="true" />}
      title={ts('controlPlaneBackupPage.sections.snapshots.title')}
      description={ts('controlPlaneBackupPage.sections.snapshots.description')}
      summary={
        newest
          ? `${countLine} · ${ts('controlPlaneBackupPage.sections.snapshots.newest', { age: formatAge(newest) })}`
          : countLine
      }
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
                    title: tr('snapshots.created', { name: b.name }),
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
              ? tr('snapshots.backingUp')
              : tr('snapshots.backUpNow')}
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
          title={tr('snapshots.masterKeyTitle')}
        >
          {tr('snapshots.masterKeyBody')}
        </Banner>
        {backups.length === 0 ? (
          <p className="py-2 text-sm text-muted-foreground">
            {tr('snapshots.empty')}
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
