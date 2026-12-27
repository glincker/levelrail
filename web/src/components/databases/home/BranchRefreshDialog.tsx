import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CronPreview } from '@/components/CronPreview'
import { ZoneInput } from '@/components/schedule/ZoneInput'
import { useInstanceZone } from '@/hooks/useInstanceZone'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { ApiError } from '@/lib/apiError'
import { isValidTimeZone, parseCron } from '@/lib/cronNext'
import { formatDateTime } from '@/lib/formatDate'
import {
  useBranchRefresh,
  useBranchRefreshAction,
  type BranchRefresh,
  type BranchRefreshRun,
  type BranchRefreshStatus,
} from '../../../queries/databaseBranches'

const DEFAULT_CRON = '0 3 * * 1'

const STATUS_VARIANT: Record<
  BranchRefreshStatus,
  'success' | 'destructive' | 'muted'
> = {
  running: 'muted',
  succeeded: 'success',
  failed: 'destructive',
  unknown: 'destructive',
  skipped: 'muted',
  missed: 'muted',
  interrupted: 'destructive',
}

function RunRow({ run }: Readonly<{ run: BranchRefreshRun }>) {
  const { t } = useTranslation('dbBranches')
  return (
    <li className="space-y-1 px-3 py-2 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant={STATUS_VARIANT[run.status]}>
          {t(`refresh.status.${run.status}`)}
        </Badge>
        <span>{formatDateTime(new Date(run.started_at))}</span>
        <span className="text-xs text-muted-foreground">
          {t(`refresh.startedBy.${run.started_by}`)}
        </span>
      </div>
      {run.reason ? (
        <p className="text-xs break-words text-muted-foreground">
          {run.reason}
        </p>
      ) : null}
    </li>
  )
}

function RefreshForm({
  database,
  branch,
  data,
}: Readonly<{ database: string; branch: string; data: BranchRefresh }>) {
  const { t } = useTranslation('dbBranches')
  const action = useBranchRefreshAction(database, branch)
  const [cron, setCron] = useState(data.schedule?.cron ?? DEFAULT_CRON)
  const instanceZone = useInstanceZone(!data.schedule)
  const [zoneDraft, setTimezone] = useState<string | null>(null)
  const timezone = zoneDraft ?? data.schedule?.timezone ?? instanceZone
  const [typed, setTyped] = useState('')
  const schedule = data.schedule
  const running = data.runs.some((r) => r.status === 'running')
  const confirmed = data.available && typed === branch && !action.isPending
  const valid = parseCron(cron) !== null && isValidTimeZone(timezone.trim())

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (!confirmed || !valid) return
    action.mutate(
      { kind: 'set', cron: cron.trim(), timezone: timezone.trim() },
      {
        onSuccess: () => {
          setTyped('')
          toast.add({ title: t('refresh.saved'), type: 'success' })
        },
      },
    )
  }

  function change(kind: 'run' | 'pause' | 'remove') {
    action.mutate(
      { kind },
      {
        onSuccess: () => {
          setTyped('')
          toast.add({ title: t(`refresh.done.${kind}`), type: 'success' })
        },
      },
    )
  }

  return (
    <form onSubmit={submit} className="grid gap-4">
      {data.available ? (
        <p className="text-sm text-muted-foreground">
          {t(data.masked ? 'refresh.masked' : 'refresh.unmasked')}
        </p>
      ) : (
        <Alert>
          <AlertDescription>
            {t('refresh.refused', { reason: data.reason })}
          </AlertDescription>
        </Alert>
      )}
      {schedule ? (
        <div className="flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-sm">
          <Badge variant={schedule.enabled ? 'success' : 'muted'}>
            {t(schedule.enabled ? 'refresh.on' : 'refresh.paused')}
          </Badge>
          <span className="min-w-0 flex-1 break-words">
            {schedule.next_run_at
              ? t('refresh.next', {
                  date: formatDateTime(new Date(schedule.next_run_at)),
                })
              : schedule.new_columns?.length
                ? t('refresh.newColumns', {
                    columns: schedule.new_columns.join(', '),
                  })
                : schedule.paused_reason}
          </span>
          {schedule.enabled ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={action.isPending}
              onClick={() => {
                change('pause')
              }}
            >
              {t('refresh.pause')}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={action.isPending}
            onClick={() => {
              change('remove')
            }}
          >
            {t('refresh.remove')}
          </Button>
        </div>
      ) : null}
      <div className="grid gap-3 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="refresh-cron">{t('refresh.cron')}</FieldLabel>
          <Input
            id="refresh-cron"
            value={cron}
            autoComplete="off"
            spellCheck={false}
            aria-describedby="refresh-cron-help"
            onChange={(e) => {
              setCron(e.target.value)
            }}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="refresh-zone">
            {t('refresh.timezone')}
          </FieldLabel>
          <ZoneInput
            id="refresh-zone"
            value={timezone}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setTimezone(e.target.value)
            }}
          />
        </Field>
      </div>
      <div id="refresh-cron-help" className="space-y-2">
        <p className="text-xs text-muted-foreground">
          {t('refresh.minInterval', { interval: data.min_interval })}
        </p>
        <CronPreview cron={cron} timezone={timezone} />
      </div>
      <Field>
        <FieldLabel htmlFor="refresh-confirm">
          {t('confirm.typeName', { name: branch })}
        </FieldLabel>
        <Input
          id="refresh-confirm"
          value={typed}
          autoComplete="off"
          spellCheck={false}
          disabled={!data.available}
          aria-describedby="refresh-warning"
          onChange={(e) => {
            setTyped(e.target.value)
          }}
        />
        <p id="refresh-warning" className="text-xs text-muted-foreground">
          {t('refresh.warning')}
        </p>
      </Field>
      {action.error ? (
        <Alert variant="destructive">
          <AlertDescription>{action.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <section aria-labelledby="refresh-runs" className="space-y-2">
        <h3 id="refresh-runs" className="text-sm font-medium">
          {t('refresh.runs')}
        </h3>
        {data.runs.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('refresh.noRuns')}</p>
        ) : (
          <ul className="divide-y rounded-lg border">
            {data.runs.map((run) => (
              <RunRow key={run.id} run={run} />
            ))}
          </ul>
        )}
      </section>
      <ModalFooter
        status={
          running ? (
            <span role="status">{t('refresh.status.running')}</span>
          ) : undefined
        }
      >
        <Button
          type="button"
          variant="outline"
          disabled={!confirmed || running}
          onClick={() => {
            change('run')
          }}
        >
          {t('refresh.runNow')}
        </Button>
        <Button type="submit" disabled={!confirmed || !valid}>
          {t('refresh.save')}
        </Button>
      </ModalFooter>
    </form>
  )
}

/** BranchRefreshDialog sets when a branch gets a new copy of its parent's data, and shows how past refreshes ended. */
export function BranchRefreshDialog({
  database,
  branch,
  onClose,
}: Readonly<{ database: string; branch: string; onClose: () => void }>) {
  const { t } = useTranslation('dbBranches')
  const { data, error } = useBranchRefresh(database, branch)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('refresh.title', { name: branch })}
      subtitle={t('refresh.description')}
      focusBody
    >
      {data ? (
        <RefreshForm database={database} branch={branch} data={data} />
      ) : error ? (
        <Alert variant="destructive">
          <AlertDescription>
            {error instanceof ApiError && error.status === 403
              ? t('refresh.noAccess')
              : t('refresh.loadFailed', { error: error.message })}
          </AlertDescription>
        </Alert>
      ) : (
        <Skeleton className="h-48 w-full" />
      )}
    </ModalShell>
  )
}

// ref: b10fe6714e2e
