import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from './settingsKit/SettingsSection'
import { LoadError } from './LoadError'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { formatAge } from '../lib/format'
import { useBackupTargetsOptional } from '../queries/backupTargets'
import {
  useControlPlaneStandby,
  useSetControlPlaneStandby,
  type ControlPlaneStandby,
} from '../queries/controlPlaneStandby'
import { SetupLink } from '@/components/SetupLink'

const NONE = 'none'

function durationText(seconds: number): string {
  return seconds % 60 === 0 ? `${String(seconds / 60)}m` : `${String(seconds)}s`
}

function StandbyForm({ status }: { status: ControlPlaneStandby }) {
  const { t } = useTranslation('controlPlaneStandby')
  const list = useBackupTargetsOptional()
  const targets = list.data ?? []
  const save = useSetControlPlaneStandby()
  const [target, setTarget] = useState(status.target_id)
  const [interval, setIntervalText] = useState(
    durationText(status.interval_seconds),
  )
  const [staleAfter, setStaleAfter] = useState(
    durationText(status.stale_after_seconds),
  )

  if (list.isError && !list.data) {
    return (
      <LoadError
        title={t('target')}
        error={list.error}
        onRetry={() => void list.refetch()}
      />
    )
  }
  if (!list.data) return null
  if (targets.length === 0 && status.target_id === '') {
    return (
      <p className="text-sm text-muted-foreground">
        {t('noTargets')}{' '}
        <SetupLink to="/settings/backup-targets" labelKey="addBackupTarget" />
      </p>
    )
  }

  return (
    <form
      className="grid items-end gap-3 sm:grid-cols-4"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(
          { target_id: target, interval, stale_after: staleAfter },
          {
            onSuccess: () => {
              toast.add({ title: t('saved'), type: 'success' })
            },
            onError: (err) => {
              toast.add({ title: err.message, type: 'error' })
            },
          },
        )
      }}
    >
      <Field>
        <FieldLabel htmlFor="standby-target">{t('target')}</FieldLabel>
        <Select
          value={target === '' ? NONE : target}
          onValueChange={(v) => {
            if (v !== null) setTarget(v === NONE ? '' : v)
          }}
        >
          <SelectTrigger id="standby-target" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={NONE}>{t('none')}</SelectItem>
            {targets.map((d) => (
              <SelectItem key={d.id} value={d.id}>
                {d.name} ({d.bucket})
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field>
        <FieldLabel htmlFor="standby-interval">{t('interval')}</FieldLabel>
        <Input
          id="standby-interval"
          value={interval}
          onChange={(e) => {
            setIntervalText(e.target.value)
          }}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor="standby-stale">{t('staleAfter')}</FieldLabel>
        <Input
          id="standby-stale"
          value={staleAfter}
          onChange={(e) => {
            setStaleAfter(e.target.value)
          }}
        />
      </Field>
      <Button type="submit" disabled={save.isPending}>
        {t('save')}
      </Button>
    </form>
  )
}

export function ControlPlaneStandbyCard() {
  const { t } = useTranslation('controlPlaneStandby')
  const { t: ts } = useTranslation('settingsSections')
  const { data: status } = useControlPlaneStandby()

  // 501 without a master key and 403 for a non-root session.
  if (!status) return null

  const bad = status.state === 'failed' || status.state === 'stale'
  return (
    <SettingsSection
      id="standby"
      icon={<ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('title')}
      description={t('description')}
      summary={t(status.state)}
      keywords={ts('controlPlaneBackupPage.sections.standby.keywords')}
      attention={bad ? { label: t(status.state) } : undefined}
    >
      <div className="space-y-3 p-4">
        <p
          role="status"
          className={
            bad
              ? 'text-sm font-medium text-destructive'
              : 'text-sm font-medium text-foreground'
          }
        >
          {t(status.state)}
          {status.error ? `: ${status.error}` : null}
        </p>
        {status.state === 'off' ? null : (
          <div className="space-y-1 text-xs text-muted-foreground">
            <p>
              {status.last_sync_at
                ? t('lastSync', { age: formatAge(status.last_sync_at) })
                : t('never')}
            </p>
            {status.object_key ? (
              <>
                <p className="break-all">
                  {t('object', {
                    key: status.object_key,
                    kb: Math.round((status.size_bytes ?? 0) / 1024),
                  })}
                </p>
                <p>{t('restoreHint')}</p>
              </>
            ) : null}
          </div>
        )}
        <StandbyForm key={status.target_id} status={status} />
        <p className="text-xs text-muted-foreground">{t('oldCopies')}</p>
      </div>
    </SettingsSection>
  )
}

// ref: cf93c90a64f5
