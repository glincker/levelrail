import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CopyGlassIcon, FileTextGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { SettingsSection } from './settingsKit/SettingsSection'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import {
  backupCopyListQueryOptions,
  backupCopySettingsQueryOptions,
  useSetBackupCopySettings,
} from '../queries/backupCopies'
import type { BackupCopy, BackupCopyStatus } from '../types/backupCopy'
import type { BackupTarget } from '../types/backupTarget'
import { formatDateTime } from '@/lib/formatDate'
import { LoadError } from './LoadError'

const STATUS_VARIANT: Record<
  BackupCopyStatus,
  'success' | 'warning' | 'destructive' | 'info'
> = {
  succeeded: 'success',
  copying: 'info',
  pending: 'warning',
  failed: 'destructive',
}

// Compact "1h 5m" style lag from seconds.
function formatLag(seconds: number): string {
  if (seconds < 60) return `${seconds}s`
  const m = Math.floor(seconds / 60)
  if (m < 60) return `${m}m`
  const h = Math.floor(m / 60)
  return m % 60 === 0 ? `${h}h` : `${h}h ${m % 60}m`
}

export function BackupCopiesSection({ targets }: { targets: BackupTarget[] }) {
  const { t } = useTranslation('settings')
  const { t: ts } = useTranslation('settingsSections')
  const settings = useQuery(backupCopySettingsQueryOptions())
  const copies = useQuery(backupCopyListQueryOptions())
  const save = useSetBackupCopySettings()
  const [draft, setDraft] = useState<string | null>(null)

  const saved = settings.data
  const target = draft ?? saved?.target_id ?? ''
  const enabled = saved?.enabled ?? false

  const apply = (nextEnabled: boolean, targetId: string) => {
    save.mutate(
      { enabled: nextEnabled, target_id: targetId },
      {
        onSuccess: () => {
          setDraft(null)
          toast.add({ title: t('backupCopies.saved'), type: 'success' })
        },
        onError: (error) => {
          toast.add({
            title: t('backupCopies.saveFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  const columns: ResponsiveColumn<BackupCopy>[] = [
    {
      id: 'resource',
      primary: true,
      header: t('backupCopies.table.resource'),
      cell: (row) => (
        <span className="font-medium text-foreground">{row.resource}</span>
      ),
    },
    {
      id: 'status',
      header: t('backupCopies.table.status'),
      cell: (row) => (
        <span className="flex flex-wrap items-center gap-1.5">
          <Badge variant={STATUS_VARIANT[row.status]}>
            {t(`backupCopies.status.${row.status}`)}
          </Badge>
          {row.status === 'succeeded' ? (
            <span
              className="inline-flex items-center gap-1 text-xs text-muted-foreground"
              title={t('backupCopies.manifestTip')}
              data-testid="copy-manifest"
            >
              <FileTextGlassIcon className="size-5" aria-hidden="true" />
              {t('backupCopies.manifest')}
            </span>
          ) : null}
        </span>
      ),
    },
    {
      id: 'lag',
      header: t('backupCopies.table.lag'),
      priority: 2,
      cell: (row) => (
        <span className="text-muted-foreground">
          {formatLag(row.lag_seconds)}
        </span>
      ),
    },
    {
      id: 'finished',
      header: t('backupCopies.table.finished'),
      priority: 3,
      cell: (row) => (
        <span className="text-muted-foreground">
          {formatDateTime(new Date(row.backup_finished_at))}
        </span>
      ),
    },
    {
      id: 'error',
      header: t('backupCopies.table.error'),
      priority: 3,
      cell: (row) => (
        <span className="text-xs break-all text-muted-foreground">
          {row.error ?? '-'}
        </span>
      ),
    },
  ]

  return (
    <div data-testid="backup-copies" className="contents">
      <SettingsSection
        id="backup-copies"
        icon={<CopyGlassIcon size="1.4em" aria-hidden="true" />}
        title={t('backupCopies.title')}
        description={t('backupCopies.description')}
        summary={
          settings.isError && !saved
            ? undefined
            : enabled
              ? t('backupCopies.on', { name: saved?.target_name ?? '' })
              : ts('backupTargetsPage.sections.copies.summaryOff')
        }
        keywords={ts('backupTargetsPage.sections.copies.keywords')}
        modified={enabled}
      >
        <div className="space-y-4 p-4">
          {settings.isError && !saved ? (
            <LoadError
              error={settings.error}
              onRetry={() => void settings.refetch()}
            />
          ) : null}
          <div
            className={
              settings.isError && !saved
                ? 'hidden'
                : 'flex flex-wrap items-end gap-4'
            }
          >
            <Field>
              <FieldLabel htmlFor="backup-copy-target">
                {t('backupCopies.destination')}
              </FieldLabel>
              <Select
                value={target}
                onValueChange={(v) => {
                  setDraft(v)
                }}
              >
                <SelectTrigger id="backup-copy-target" className="min-w-56">
                  <SelectValue placeholder={t('backupCopies.choose')} />
                </SelectTrigger>
                <SelectContent>
                  {targets.map((tg) => (
                    <SelectItem key={tg.id} value={tg.id}>
                      {tg.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Button
              type="button"
              size="sm"
              disabled={save.isPending || target === ''}
              onClick={() => {
                apply(true, target)
              }}
            >
              {enabled && draft === null
                ? t('backupCopies.update')
                : t('backupCopies.enable')}
            </Button>
            {enabled ? (
              <label className="flex items-center gap-2 text-sm">
                <Switch
                  checked={enabled}
                  disabled={save.isPending}
                  onCheckedChange={(on) => {
                    apply(on, target)
                  }}
                  aria-label={t('backupCopies.toggle')}
                />
                {t('backupCopies.on', { name: saved?.target_name ?? '' })}
              </label>
            ) : null}
          </div>
          {copies.isError && !copies.data ? (
            <LoadError
              error={copies.error}
              onRetry={() => void copies.refetch()}
            />
          ) : (copies.data ?? []).length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('backupCopies.empty')}
            </p>
          ) : (
            <ResponsiveTable
              rows={copies.data ?? []}
              columns={columns}
              getRowId={(row) => row.backup_id}
              ariaLabel={t('backupCopies.table.label')}
              flush
            />
          )}
        </div>
      </SettingsSection>
    </div>
  )
}
