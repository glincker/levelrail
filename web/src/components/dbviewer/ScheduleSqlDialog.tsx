import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useInstanceZone } from '@/hooks/useInstanceZone'
import { ZoneInput } from '../schedule/ZoneInput'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useCreateSqlSchedule,
  useUpdateSqlSchedule,
  type SqlSchedule,
} from '../../queries/sqlSchedules'
import { parseCron } from '../../lib/cronNext'
import { CronPreview } from '../CronPreview'

const PRESETS = [
  { key: 'hourly', cron: '0 * * * *' },
  { key: 'daily', cron: '0 3 * * *' },
  { key: 'weekly', cron: '0 3 * * 1' },
] as const

// A block comment ends at its first terminator, so skipping never backtracks.
const READS =
  /^(?:\s|--[^\n]*\n|\/\*[^*]*\*+(?:[^/*][^*]*\*+)*\/|\()*(?:select|with|values)\b/i

interface ScheduleSqlDialogProps {
  databaseName: string
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The statement to schedule. It is fixed once saved. */
  sql: string
  /** Set to change the name and times of an existing schedule instead. */
  schedule?: SqlSchedule
  /** False for engines that can only schedule reads. */
  canScheduleWrites: boolean
}

/** Puts the current statement on a cron schedule, or edits the name and times of one. */
export function ScheduleSqlDialog(props: ScheduleSqlDialogProps) {
  const { t } = useTranslation(['databases', 'sqlSchedules'])
  return (
    <ModalShell
      open={props.open}
      onOpenChange={props.onOpenChange}
      size="md"
      keepOpenOnOutsidePress
      title={
        props.schedule
          ? t('sqlSchedules:editTitle')
          : t('sqlSchedules:createTitle')
      }
      subtitle={
        props.schedule
          ? t('sqlSchedules:editHint')
          : t('sqlSchedules:createHint')
      }
      focusBody
    >
      {props.open ? <ScheduleSqlForm {...props} /> : null}
    </ModalShell>
  )
}

function ScheduleSqlForm({
  databaseName,
  onOpenChange,
  sql,
  schedule,
  canScheduleWrites,
}: ScheduleSqlDialogProps) {
  const { t } = useTranslation(['databases', 'sqlSchedules'])
  const isRoot = useIsRoot()
  const [name, setName] = useState(schedule?.name ?? '')
  const [cron, setCron] = useState(schedule?.cron ?? PRESETS[1].cron)
  const instanceZone = useInstanceZone(!schedule)
  const [zoneDraft, setTimezone] = useState<string | null>(null)
  const timezone = zoneDraft ?? schedule?.timezone ?? instanceZone
  const [changesData, setChangesData] = useState(() => !READS.test(sql))
  const [typed, setTyped] = useState('')
  const create = useCreateSqlSchedule(databaseName)
  const update = useUpdateSqlSchedule(databaseName)
  const pending = create.isPending || update.isPending
  const error = create.error ?? update.error
  const writeAllowed = canScheduleWrites && isRoot
  const writes = !schedule && changesData
  const cronValid = parseCron(cron) !== null
  const ready =
    name.trim() !== '' &&
    cronValid &&
    (!writes || (writeAllowed && typed === databaseName))

  function saved(result: SqlSchedule) {
    onOpenChange(false)
    toast.add({
      title: t('sqlSchedules:saved', { name: result.name }),
      type: 'success',
    })
  }

  function submit() {
    const values = {
      name: name.trim(),
      cron: cron.trim(),
      timezone: timezone.trim(),
    }
    if (schedule) {
      update.mutate({ id: schedule.id, ...values }, { onSuccess: saved })
      return
    }
    create.mutate({ ...values, sql, writes }, { onSuccess: saved })
  }

  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (ready && !pending) submit()
      }}
    >
      <label className="space-y-1 text-sm">
        <span>{t('sqlSchedules:name')}</span>
        <Input
          value={name}
          maxLength={120}
          autoComplete="off"
          placeholder={t('sqlSchedules:namePlaceholder')}
          onChange={(e) => {
            setName(e.target.value)
          }}
        />
      </label>
      <pre className="max-h-32 overflow-auto whitespace-pre-wrap break-words rounded-md border border-border bg-muted/40 p-2 font-mono text-xs">
        {schedule?.sql ?? sql}
      </pre>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="space-y-1 text-sm">
          <span>{t('sqlSchedules:cron')}</span>
          <Input
            value={cron}
            className="font-mono"
            aria-invalid={!cronValid}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setCron(e.target.value)
            }}
          />
        </label>
        <label className="space-y-1 text-sm">
          <span>{t('sqlSchedules:timezone')}</span>
          <ZoneInput
            value={timezone}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setTimezone(e.target.value)
            }}
          />
        </label>
        <div
          role="group"
          aria-label={t('sqlSchedules:presets')}
          className="flex flex-wrap gap-2 sm:col-span-2"
        >
          {PRESETS.map((p) => (
            <Button
              key={p.key}
              type="button"
              size="sm"
              variant={cron === p.cron ? 'default' : 'outline'}
              aria-pressed={cron === p.cron}
              onClick={() => {
                setCron(p.cron)
              }}
            >
              {t(`sqlSchedules:preset.${p.key}`)}
            </Button>
          ))}
        </div>
      </div>
      <CronPreview cron={cron} timezone={timezone} />
      {schedule ? null : (
        <div className="space-y-3 border-t border-border pt-3">
          <label className="flex items-center gap-2 text-sm">
            <Switch
              checked={changesData}
              onCheckedChange={(next) => {
                setChangesData(next)
              }}
            />
            <span>{t('sqlSchedules:changesData')}</span>
          </label>
          {writes && !writeAllowed ? (
            <p role="alert" className="text-sm text-destructive">
              {canScheduleWrites
                ? t('sqlSchedules:needsAdmin')
                : t('sqlSchedules:readsOnly')}
            </p>
          ) : null}
          {writes && writeAllowed ? (
            <label className="block space-y-1 text-sm">
              <span>
                {t('sqlSchedules:confirmName', {
                  name: databaseName,
                })}
              </span>
              <Input
                value={typed}
                autoComplete="off"
                spellCheck={false}
                onChange={(e) => {
                  setTyped(e.target.value)
                }}
              />
            </label>
          ) : null}
        </div>
      )}
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : null}
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          onClick={() => {
            onOpenChange(false)
          }}
        >
          {t('viewer.console.cancel')}
        </Button>
        <Button
          type="submit"
          variant={writes ? 'destructive' : 'default'}
          disabled={!ready || pending}
        >
          {schedule ? t('sqlSchedules:saveEdit') : t('sqlSchedules:create')}
        </Button>
      </ModalFooter>
    </form>
  )
}

// ref: 0ce533496fb1
