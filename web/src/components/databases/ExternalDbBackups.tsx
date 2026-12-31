import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { BackupErrorHint } from '@/components/backups/BackupErrorHint'
import { CronPreview } from '@/components/CronPreview'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldLabel } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { formatDateTime } from '@/lib/formatDate'
import { formatBytes } from '../../lib/format'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import {
  useClearExternalSchedule,
  useExternalBackups,
  useRunExternalBackup,
  useSaveExternalSchedule,
  useTestExternalBackup,
  type ExternalBackupRun,
  type ExternalBackupSchedule,
} from '../../queries/externalDbBackups'
import { SetupLink } from '@/components/SetupLink'

const DEFAULT_CRON = '0 3 * * *'
const DEFAULT_KEEP = 7

const onError = (e: Error) => {
  toast.add({ title: e.message, type: 'error' })
}

function ScheduleFields({
  name,
  saved,
  canEdit,
}: {
  name: string
  saved: ExternalBackupSchedule | undefined
  canEdit: boolean
}) {
  const { t } = useTranslation('externalDbBackups')
  const targets = useBackupTargetsOptional().data ?? []
  const save = useSaveExternalSchedule(name)
  const clear = useClearExternalSchedule(name)
  const run = useRunExternalBackup(name)
  const [targetId, setTargetId] = useState(saved?.target_id ?? '')
  const [cron, setCron] = useState(saved?.schedule ?? DEFAULT_CRON)
  const [keep, setKeep] = useState(String(saved?.retain ?? DEFAULT_KEEP))
  const target =
    targetId || (targets.length === 1 ? (targets[0]?.id ?? '') : '')
  const keepCount = Number(keep)
  const valid = target !== '' && cron.trim() !== '' && keepCount >= 0

  if (targets.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('noTargets')}{' '}
        <SetupLink to="/settings/backup-targets" labelKey="addBackupTarget" />
      </p>
    )
  }
  return (
    <div className="space-y-3">
      <div className="grid gap-3 sm:grid-cols-3">
        <Field>
          <FieldLabel htmlFor="extdb-backup-target">{t('target')}</FieldLabel>
          <Select<string>
            value={target}
            onValueChange={(v: string | null) => {
              setTargetId(v ?? '')
            }}
          >
            <SelectTrigger id="extdb-backup-target" className="w-full">
              <SelectValue placeholder={t('target')} />
            </SelectTrigger>
            <SelectContent>
              {targets.map((x) => (
                <SelectItem key={x.id} value={x.id}>
                  {x.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="extdb-backup-cron">{t('schedule')}</FieldLabel>
          <Input
            id="extdb-backup-cron"
            value={cron}
            onChange={(e) => {
              setCron(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="extdb-backup-keep">{t('keep')}</FieldLabel>
          <Input
            id="extdb-backup-keep"
            type="number"
            min={0}
            value={keep}
            onChange={(e) => {
              setKeep(e.target.value)
            }}
          />
        </Field>
      </div>
      <CronPreview cron={cron} timezone={saved?.timezone ?? ''} />
      {saved ? (
        <label className="flex items-center gap-2 text-sm">
          <Switch
            checked={saved.paused === true}
            disabled={!canEdit || save.isPending}
            onCheckedChange={(paused: boolean) => {
              save.mutate({ ...saved, paused }, { onError })
            }}
          />
          {t('paused')}
        </label>
      ) : null}
      {canEdit ? (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            disabled={!valid || save.isPending}
            onClick={() => {
              save.mutate(
                {
                  target_id: target,
                  schedule: cron.trim(),
                  timezone: saved?.timezone,
                  retain: keepCount,
                  retain_days: saved?.retain_days,
                  paused: saved?.paused,
                },
                {
                  onSuccess: () => {
                    toast.add({ title: t('saved'), type: 'success' })
                  },
                  onError,
                },
              )
            }}
          >
            {t('save')}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={target === '' || run.isPending}
            onClick={() => {
              run.mutate(target, {
                onSuccess: () => {
                  toast.add({ title: t('started'), type: 'success' })
                },
                onError,
              })
            }}
          >
            {t('runNow')}
          </Button>
          {saved ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={clear.isPending}
              onClick={() => {
                clear.mutate(undefined, { onError })
              }}
            >
              {t('remove')}
            </Button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}

function RunRow({
  name,
  run,
  canEdit,
}: {
  name: string
  run: ExternalBackupRun
  canEdit: boolean
}) {
  const { t } = useTranslation('externalDbBackups')
  const test = useTestExternalBackup(name)
  return (
    <li className="space-y-1 px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <Badge
          variant={
            run.status === 'failed'
              ? 'destructive'
              : run.status === 'succeeded'
                ? 'success'
                : 'outline'
          }
        >
          {t(`status.${run.status}`, { defaultValue: run.status })}
        </Badge>
        <span className="text-muted-foreground">
          {formatDateTime(run.started_at)}
        </span>
        {run.size_bytes ? <span>{formatBytes(run.size_bytes)}</span> : null}
        {run.test_status ? (
          <Badge
            variant={
              run.test_status === 'failed'
                ? 'destructive'
                : run.test_status === 'passed'
                  ? 'success'
                  : 'outline'
            }
          >
            {t(`test.${run.test_status}`, { defaultValue: run.test_status })}
          </Badge>
        ) : null}
        {canEdit && run.status === 'succeeded' ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="ml-auto"
            disabled={test.isPending || run.test_status === 'running'}
            onClick={() => {
              test.mutate(run.id, { onError })
            }}
          >
            {t('testRestore')}
          </Button>
        ) : null}
      </div>
      {run.error ? (
        <p className="break-words text-xs text-destructive">{run.error}</p>
      ) : null}
      {run.status === 'failed' ? (
        <BackupErrorHint error={run.error} className="block" />
      ) : null}
      {run.test_detail ? (
        <p className="break-words text-xs text-muted-foreground">
          {run.test_detail}
        </p>
      ) : null}
    </li>
  )
}

export function ExternalDbBackups({ name }: { name: string }) {
  const { t } = useTranslation('externalDbBackups')
  const query = useExternalBackups(name)
  const { can } = useAbilities()
  const canEdit = can('root')

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <p className="text-sm text-muted-foreground">{t('description')}</p>
      </CardHeader>
      <CardContent className="space-y-4">
        {query.isError ? (
          <LoadError error={query.error} onRetry={() => void query.refetch()} />
        ) : null}
        {query.data ? (
          <>
            <ScheduleFields
              key={query.data.schedule?.target_id ?? 'new'}
              name={name}
              saved={query.data.schedule}
              canEdit={canEdit}
            />
            {query.data.runs.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t('noRuns')}</p>
            ) : (
              <ul className="divide-y divide-border rounded-md border border-border text-sm">
                {query.data.runs.map((r) => (
                  <RunRow key={r.id} name={name} run={r} canEdit={canEdit} />
                ))}
              </ul>
            )}
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: fe41f0234031
