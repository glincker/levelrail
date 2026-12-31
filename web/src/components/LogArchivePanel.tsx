import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ArchiveGlassIcon } from '@thesvg/ui-react'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ApiError } from '../lib/apiError'
import {
  useDeleteLogArchivePolicy,
  useLogArchivePolicies,
  useSetLogArchivePolicy,
  useStorageDestinationsOptional,
} from '../queries/storage'
import { LogArchiveDumpAndRuns } from './LogArchiveDumpAndRuns'
import { LogArchiveObjects } from './LogArchiveObjects'
import type { LogArchivePolicy, StorageDestination } from '../types/storage'
import { formatDateTime } from '@/lib/formatDate'

const INTERVALS = ['15m', '30m', '1h', '6h', '12h', '24h']

function normalizeInterval(interval: string): string {
  const match = /^(\d+)h(\d+)m/.exec(interval)
  if (!match) return interval
  const hours = Number(match[1])
  const minutes = Number(match[2])
  if (hours > 0 && minutes === 0) return `${hours}h`
  if (hours === 0) return `${minutes}m`
  return interval
}

function PolicyForm({
  appName,
  destinations,
  policy,
}: {
  appName: string
  destinations: StorageDestination[]
  policy: LogArchivePolicy | undefined
}) {
  const [target, setTarget] = useState(
    policy?.target_id ?? destinations[0]?.id ?? '',
  )
  const [interval, setInterval] = useState(
    policy ? normalizeInterval(policy.interval) : '1h',
  )
  const [retention, setRetention] = useState(
    String(policy?.retention_days ?? 30),
  )
  const [enabled, setEnabled] = useState(policy?.enabled ?? true)
  const save = useSetLogArchivePolicy()
  const remove = useDeleteLogArchivePolicy()
  const { t } = useTranslation('storage')
  const [confirming, setConfirming] = useState(false)
  const retentionDays = Number.parseInt(retention, 10)
  const retentionValid = Number.isInteger(retentionDays) && retentionDays >= 0

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (target === '' || !retentionValid) return
        save.mutate(
          {
            app_name: appName,
            target_id: target,
            interval,
            retention_days: retentionDays,
            enabled,
          },
          {
            onSuccess: () => {
              toast.add({ title: t('archivePolicy.saved'), type: 'success' })
            },
          },
        )
      }}
    >
      <div className="grid gap-4 sm:grid-cols-3">
        <Field>
          <FieldLabel htmlFor={`archive-target-${appName}`}>
            {t('archivePolicy.destination')}
          </FieldLabel>
          <Select
            value={target}
            onValueChange={(v) => {
              if (v !== null) setTarget(v)
            }}
          >
            <SelectTrigger id={`archive-target-${appName}`} className="w-full">
              <SelectValue placeholder={t('archivePolicy.chooseDestination')} />
            </SelectTrigger>
            <SelectContent>
              {destinations.map((d) => (
                <SelectItem key={d.id} value={d.id}>
                  {d.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor={`archive-interval-${appName}`}>
            {t('archivePolicy.shipEvery')}
          </FieldLabel>
          <Select
            value={interval}
            onValueChange={(v) => {
              if (v !== null) setInterval(v)
            }}
          >
            <SelectTrigger
              id={`archive-interval-${appName}`}
              className="w-full"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {(INTERVALS.includes(interval)
                ? INTERVALS
                : [interval, ...INTERVALS]
              ).map((i) => (
                <SelectItem key={i} value={i}>
                  {i}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor={`archive-retention-${appName}`}>
            {t('archivePolicy.keepDays')}
          </FieldLabel>
          <Input
            id={`archive-retention-${appName}`}
            inputMode="numeric"
            value={retention}
            onChange={(e) => {
              setRetention(e.target.value)
            }}
          />
          <FieldDescription>{t('archivePolicy.forever')}</FieldDescription>
        </Field>
      </div>
      <div className="flex items-center gap-2 text-sm">
        <Switch
          id={`archive-enabled-${appName}`}
          checked={enabled}
          onCheckedChange={setEnabled}
        />
        <label htmlFor={`archive-enabled-${appName}`}>
          {t('archivePolicy.enabled')}
        </label>
      </div>
      {policy?.last_error ? (
        <Alert variant="destructive">
          <AlertTitle>{t('archivePolicy.lastFailed')}</AlertTitle>
          <AlertDescription>{policy.last_error}</AlertDescription>
        </Alert>
      ) : policy?.last_success_at ? (
        <p className="text-sm text-muted-foreground">
          {t('archivePolicy.lastSuccess', {
            time: formatDateTime(new Date(policy.last_success_at)),
          })}
        </p>
      ) : null}
      {save.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {save.error.message}
        </p>
      ) : null}
      <div className="flex gap-2">
        <Button
          type="submit"
          disabled={save.isPending || target === '' || !retentionValid}
        >
          {policy ? t('archivePolicy.update') : t('archivePolicy.start')}
        </Button>
        {policy ? (
          <Button
            type="button"
            variant="outline"
            disabled={remove.isPending}
            onClick={() => {
              remove.reset()
              setConfirming(true)
            }}
          >
            {t('archivePolicy.stop')}
          </Button>
        ) : null}
      </div>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={
          appName === ''
            ? t('logArchiveStop.titleAll')
            : t('logArchiveStop.title', { scope: appName })
        }
        description={t('logArchiveStop.body')}
        confirmLabel={t('logArchiveStop.confirm')}
        tone="destructive"
        pending={remove.isPending}
        error={remove.isError ? remove.error.message : null}
        onConfirm={() => {
          remove.mutate(appName, {
            onSuccess: () => {
              setConfirming(false)
              toast.add({
                title: t('archivePolicy.removed'),
                type: 'success',
              })
            },
          })
        }}
      />
    </form>
  )
}

// Archive controls for one app (appName) or every app (appName ''):
// schedule policy, dump-now, run history, and archived object browser.
export function LogArchivePanel({ appName }: { appName: string }) {
  const destinations = useStorageDestinationsOptional()
  const policies = useLogArchivePolicies()
  const { t } = useTranslation('storage')
  const scope = appName === '' ? t('archiveRuns.allApps') : appName

  if (destinations.isError || policies.isError) {
    const error = destinations.error ?? policies.error
    const notConfigured = error instanceof ApiError && error.status === 501
    return (
      <Alert>
        <AlertTitle>
          {notConfigured
            ? t('archivePolicy.notConfigured')
            : t('archivePolicy.loadError')}
        </AlertTitle>
        <AlertDescription>
          {notConfigured
            ? t('archivePolicy.setKey')
            : (error?.message ?? t('archivePolicy.unknownError'))}
        </AlertDescription>
      </Alert>
    )
  }
  if (destinations.isPending || policies.isPending) {
    return <ListSkeleton rows={3} />
  }

  const policy = policies.data.find((p) => p.app_name === appName)
  const dests = destinations.data

  if (dests.length === 0) {
    return (
      <Alert>
        <AlertTitle>{t('archivePolicy.noDestination')}</AlertTitle>
        <AlertDescription>
          {t('archivePolicy.connectBucket', { scope })}
        </AlertDescription>
      </Alert>
    )
  }

  const objectsTarget = policy?.target_id ?? dests[0]?.id ?? ''

  return (
    <div className="space-y-8">
      <section aria-labelledby={`archive-policy-${appName}`}>
        <h2
          id={`archive-policy-${appName}`}
          className="mb-3 flex items-center gap-2 text-sm font-semibold text-foreground"
        >
          <ArchiveGlassIcon className="size-5" aria-hidden="true" />
          {t('archivePolicy.schedule', { scope })}
        </h2>
        <PolicyForm
          key={policy?.id ?? 'new'}
          appName={appName}
          destinations={dests}
          policy={policy}
        />
      </section>
      <LogArchiveDumpAndRuns
        appName={appName}
        destinations={dests}
        defaultTarget={objectsTarget}
      />
      <LogArchiveObjects appName={appName} targetId={objectsTarget} />
    </div>
  )
}
