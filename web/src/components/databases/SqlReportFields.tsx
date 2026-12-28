import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'
import {
  useSaveSqlReport,
  useSqlReport,
  type SqlReport,
} from '../../queries/sqlReport'
import { useDatabase } from '../../queries/databases'

const WHEN = ['rows', 'always', 'match']
const FORMAT = ['table', 'csv']
const OPS = ['=', '!=', '>', '<', 'contains']

function Choice({
  id,
  label,
  value,
  options,
  onChange,
}: {
  id: string
  label: string
  value: string
  options: { value: string; label: string }[]
  onChange: (v: string) => void
}) {
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Select<string>
        value={value}
        onValueChange={(v: string | null) => {
          onChange(v ?? '')
        }}
      >
        <SelectTrigger id={id} className="w-full">
          <SelectValue placeholder={label}>
            {options.find((o) => o.value === value)?.label}
          </SelectValue>
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o.value} value={o.value}>
              {o.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </Field>
  )
}

function ReportForm({
  databaseName,
  scheduleId,
  saved,
  onDone,
}: {
  databaseName: string
  scheduleId: string
  saved: SqlReport
  onDone: () => void
}) {
  const { t } = useTranslation('sqlReport')
  const channels = useNotificationChannelsOptional()
  const project = useDatabase(databaseName).data.project_id
  const save = useSaveSqlReport(databaseName, scheduleId)
  const [report, setReport] = useState<SqlReport>({
    channel_id: saved.channel_id,
    when: saved.when || 'rows',
    format: saved.format || 'table',
    match_column: saved.match_column ?? '',
    match_op: saved.match_op || '>',
    match_value: saved.match_value ?? '',
  })
  const set = (patch: Partial<SqlReport>) => {
    setReport((r) => ({ ...r, ...patch }))
  }
  const send = (value: SqlReport | null) => {
    save.mutate(value, {
      onSuccess: onDone,
      onError: (e: Error) => {
        toast.add({ title: e.message, type: 'error' })
      },
    })
  }
  const match = report.when === 'match'

  return (
    <div className="space-y-3">
      {saved.stale ? (
        <p className="text-sm text-warning">{t('stale')}</p>
      ) : null}
      {saved.last_status ? (
        <p className="text-sm break-words text-muted-foreground">
          {t('last', { status: saved.last_status })}
        </p>
      ) : null}
      <Choice
        id="report-channel"
        label={t('channel')}
        value={report.channel_id}
        options={(channels.data ?? [])
          .filter(
            (c) => c.enabled && (!c.project_id || c.project_id === project),
          )
          .map((c) => ({ value: c.id, label: c.name }))}
        onChange={(v) => {
          set({ channel_id: v })
        }}
      />
      <div className="grid gap-3 sm:grid-cols-2">
        <Choice
          id="report-when"
          label={t('when')}
          value={report.when}
          options={WHEN.map((v) => ({ value: v, label: t(`whenOption.${v}`) }))}
          onChange={(v) => {
            set({ when: v })
          }}
        />
        <Choice
          id="report-format"
          label={t('format')}
          value={report.format}
          options={FORMAT.map((v) => ({
            value: v,
            label: t(`formatOption.${v}`),
          }))}
          onChange={(v) => {
            set({ format: v })
          }}
        />
      </div>
      {match ? (
        <div className="grid gap-3 sm:grid-cols-3">
          <Field>
            <FieldLabel htmlFor="report-column">{t('column')}</FieldLabel>
            <Input
              id="report-column"
              value={report.match_column}
              onChange={(e) => {
                set({ match_column: e.target.value })
              }}
            />
          </Field>
          <Choice
            id="report-op"
            label={t('operator')}
            value={report.match_op ?? '>'}
            options={OPS.map((v) => ({ value: v, label: v }))}
            onChange={(v) => {
              set({ match_op: v })
            }}
          />
          <Field>
            <FieldLabel htmlFor="report-value">{t('value')}</FieldLabel>
            <Input
              id="report-value"
              value={report.match_value}
              onChange={(e) => {
                set({ match_value: e.target.value })
              }}
            />
          </Field>
        </div>
      ) : null}
      <p className="text-sm text-muted-foreground">{t('leaves')}</p>
      <ModalFooter>
        {saved.channel_id ? (
          <Button
            variant="outline"
            disabled={save.isPending}
            onClick={() => {
              send(null)
            }}
          >
            {t('stop')}
          </Button>
        ) : null}
        <Button
          disabled={
            report.channel_id === '' ||
            (match && report.match_column === '') ||
            save.isPending
          }
          onClick={() => {
            send(report)
          }}
        >
          {t('save')}
        </Button>
      </ModalFooter>
    </div>
  )
}

function ReportBody(props: {
  databaseName: string
  scheduleId: string
  onDone: () => void
}) {
  const saved = useSqlReport(props.databaseName, props.scheduleId)
  if (saved.error) {
    return <p className="text-sm text-destructive">{saved.error.message}</p>
  }
  return saved.data ? <ReportForm {...props} saved={saved.data} /> : null
}

/** SqlReportButton sets where a schedule's result is sent. */
export function SqlReportButton({
  databaseName,
  scheduleId,
}: {
  databaseName: string
  scheduleId: string
}) {
  const { t } = useTranslation('sqlReport')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="md"
        title={t('title')}
        subtitle={t('description')}
      >
        {open ? (
          <ReportBody
            databaseName={databaseName}
            scheduleId={scheduleId}
            onDone={() => {
              setOpen(false)
            }}
          />
        ) : null}
      </ModalShell>
    </>
  )
}

// ref: ef0b5c3e2a0f
