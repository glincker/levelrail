import { LoadError } from '@/components/LoadError'
import { useEffect, useId, useState } from 'react'
import { useBlocker } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Progress } from '@/components/ui/progress'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { formatBytes, formatDate } from '../../lib/format'
import type { ApiError } from '../../lib/apiError'
import {
  parseTableName,
  tableNameProblem,
  tableOptions,
  type TableRestorePlan,
  type TableRestoreRun,
} from '../../lib/tableRestore'
import {
  usePlanTableRestore,
  useStartTableRestore,
  useTableRestoreRun,
  useTableRestores,
} from '../../queries/tableRestore'
import {
  BACKUP_HISTORY_PAGE_SIZE,
  useBackupHistory,
} from '../../queries/backupHistory'
import {
  databaseViewerKeys,
  useDatabaseSchema,
} from '../../queries/databaseViewer'
import { useRootAnswer } from '../../hooks/useIsRoot'
import type { BackupHistoryRecord } from '../../types/backupHistory'

const EARLIER_SHOWN = 5

// A table name, not text to translate.
const EXAMPLE_TABLE = 'public.orders'

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

function ErrorText({
  error,
  onRetry,
}: {
  error: ApiError | Error
  onRetry?: () => void
}) {
  const { t } = useTranslation('dbExplorerStrip')
  const forbidden = 'status' in error && error.status === 403
  if (onRetry && !forbidden) {
    return <LoadError error={error} onRetry={onRetry} />
  }
  return (
    <p role="alert" className="text-sm text-destructive">
      {error.message}
      {forbidden ? ` ${t('tableRestore.noPermission')}` : null}
    </p>
  )
}

function RunLine({ run }: { run: TableRestoreRun }) {
  const { t } = useTranslation('dbExplorerStrip')
  return (
    <li className="text-sm break-all">
      <span className="font-medium">
        {run.schema}.{run.new_table}
      </span>{' '}
      {t(`tableRestore.status.${run.status}`)}
      {run.status === 'succeeded' && run.rows !== undefined
        ? `, ${t('tableRestore.rowsCopied', { rows: run.rows })}`
        : null}
      {run.error ? `: ${run.error}` : null}
    </li>
  )
}

// Runs outlive the dialog, so an operator who left can find the result here.
function EarlierRuns({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('dbExplorerStrip')
  const runs = useTableRestores(databaseName)
  return (
    <div className="grid gap-1 text-muted-foreground">
      <h3 className="text-sm font-medium">{t('tableRestore.earlier')}</h3>
      {runs.isError ? (
        <ErrorText error={runs.error} onRetry={() => void runs.refetch()} />
      ) : null}
      {runs.isPending ? (
        <p className="text-sm">{t('tableRestore.loading')}</p>
      ) : null}
      {runs.data?.length === 0 ? (
        <p className="text-sm">{t('tableRestore.noEarlier')}</p>
      ) : null}
      <ul className="grid gap-1">
        {runs.data?.slice(0, EARLIER_SHOWN).map((run) => (
          <RunLine key={run.id} run={run} />
        ))}
      </ul>
    </div>
  )
}

function PlanSummary({ plan }: { plan: TableRestorePlan }) {
  const { t } = useTranslation('dbExplorerStrip')
  const original = `${plan.schema}.${plan.table}`
  const copy = `${plan.schema}.${plan.new_table}`
  return (
    <ul className="grid list-disc gap-1 ps-5 text-sm">
      <li>
        {t('tableRestore.plan.source', {
          id: plan.backup_id,
          taken: formatDate(plan.backup_taken_at, plan.backup_taken_at),
        })}
      </li>
      <li className="font-medium">
        {t('tableRestore.plan.target', { original, copy })}
      </li>
      <li>
        {!plan.table_exists
          ? t('tableRestore.plan.gone', { original })
          : plan.estimated_rows === undefined
            ? t('tableRestore.plan.keptUnknown', { original })
            : t('tableRestore.plan.keptRows', {
                original,
                rows: plan.estimated_rows,
              })}
      </li>
      <li>{t('tableRestore.plan.since', { original, copy })}</li>
      <li>
        {t('tableRestore.plan.notCopied', {
          list: (plan.not_copied ?? []).join(', '),
        })}
      </li>
      <li>{t('tableRestore.plan.access')}</li>
      <li>
        {t('tableRestore.plan.disk', { size: formatBytes(plan.scratch_bytes) })}
      </li>
    </ul>
  )
}

export function RestoreTableDialog({
  databaseName,
  backup,
  initialTable = '',
  onOpenTable,
  onClose,
}: {
  databaseName: string
  /** Preselected backup; the newest succeeded one otherwise. */
  backup?: BackupHistoryRecord
  initialTable?: string
  /** Present where the new table can be opened. */
  onOpenTable?: (schema: string, table: string) => void
  onClose: () => void
}) {
  const { t } = useTranslation('dbExplorerStrip')
  const id = useId()
  const queryClient = useQueryClient()
  const { root, failed: rootFailed } = useRootAnswer()
  const history = useBackupHistory(databaseName)
  const succeeded = (history.data ?? []).filter((b) => b.status === 'succeeded')
  const backups =
    backup && !succeeded.some((b) => b.id === backup.id)
      ? [backup, ...succeeded]
      : succeeded
  const [pickedBackup, setPickedBackup] = useState(backup?.id ?? '')
  const backupId = pickedBackup || backups[0]?.id || ''
  const [tableName, setTableName] = useState(initialTable)
  const [newName, setNewName] = useState('')
  const [confirmText, setConfirmText] = useState('')
  const [changed, setChanged] = useState<string | null>(null)
  const [closeAsked, setCloseAsked] = useState(false)
  const schema = useDatabaseSchema(databaseName, true)
  const planning = usePlanTableRestore(databaseName)
  const starting = useStartTableRestore(databaseName)

  const started = starting.data?.kind === 'run' ? starting.data.run : undefined
  const followed = useTableRestoreRun(databaseName, started?.id)
  const lost = followed.data === null
  const run = followed.data ?? started
  const unclear = starting.data?.kind === 'unclear' ? starting.data : null
  const busy =
    starting.isPending ||
    (!lost && run !== undefined && run.status === 'running')

  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: () => busy,
    withResolver: true,
  })

  const succeededRun = !lost && run?.status === 'succeeded'
  useEffect(() => {
    if (!succeededRun) return
    void queryClient.invalidateQueries({
      queryKey: databaseViewerKeys.schema(databaseName),
    })
  }, [succeededRun, queryClient, databaseName])

  const plan = planning.data
  // A run already sent stays on screen whatever the access check says later.
  // Without a readable user list the server still refuses; only a clear no blocks.
  const step =
    started || unclear
      ? 'result'
      : root === false
        ? 'denied'
        : root === undefined && !rootFailed
          ? 'checking'
          : plan
            ? 'review'
            : 'form'
  const problem = tableName === '' ? null : tableNameProblem(tableName, newName)
  const tables = tableOptions(schema.data)

  function requestPlan() {
    starting.reset()
    setChanged(null)
    setConfirmText('')
    planning.mutate({
      backup_id: backupId,
      ...parseTableName(tableName),
      new_table: newName || undefined,
    })
  }

  function startRestore() {
    if (!plan || confirmText !== databaseName) return
    starting.mutate(
      {
        backup_id: plan.backup_id,
        schema: plan.schema,
        table: plan.table,
        new_table: plan.new_table,
        plan_hash: plan.plan_hash,
        confirm: databaseName,
      },
      {
        // A changed plan is loaded and confirmed again, never restarted for the user.
        onError: (error) => {
          const again = planning.variables
          if (!again || !('code' in error) || error.code !== 'plan_changed') {
            return
          }
          setChanged(error.message)
          setConfirmText('')
          starting.reset()
          planning.mutate(again)
        },
      },
    )
  }

  function close() {
    if (busy) setCloseAsked(true)
    else onClose()
  }

  const leaving = blocker.status === 'blocked'

  return (
    <>
      <ModalShell
        open
        onOpenChange={(open) => {
          if (!open) close()
        }}
        keepOpenOnOutsidePress
        size="md"
        title={t('tableRestore.title', { database: databaseName })}
        subtitle={t('tableRestore.subtitle')}
        focusBody
      >
        {step === 'denied' ? (
          <p role="status" className="text-sm">
            {t('tableRestore.needsRoot')}
          </p>
        ) : null}
        {step === 'checking' ? (
          <p role="status" className="text-sm">
            {t('tableRestore.loading')}
          </p>
        ) : null}

        {step === 'form' ? (
          <form
            className="grid gap-4"
            onSubmit={(event) => {
              event.preventDefault()
              if (backupId && tableName !== '' && !problem) requestPlan()
            }}
          >
            <Field>
              <FieldLabel htmlFor={`${id}-backup`}>
                {t('tableRestore.backup')}
              </FieldLabel>
              <Select
                value={backupId}
                onValueChange={(value: string | null) => {
                  setPickedBackup(value ?? '')
                }}
              >
                <SelectTrigger id={`${id}-backup`} className="w-full">
                  <SelectValue placeholder={t('tableRestore.backup')}>
                    {(value: string) => {
                      const found = backups.find((b) => b.id === value)
                      return found
                        ? formatDate(found.started_at, found.id)
                        : t('tableRestore.backup')
                    }}
                  </SelectValue>
                </SelectTrigger>
                <SelectContent>
                  {backups.map((b) => (
                    <SelectItem key={b.id} value={b.id}>
                      {formatDate(b.started_at, b.id)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {history.isPending ? (
                <FieldDescription>{t('tableRestore.loading')}</FieldDescription>
              ) : null}
              {history.data && backups.length === 0 ? (
                <FieldDescription>
                  {(history.data?.length ?? 0) < BACKUP_HISTORY_PAGE_SIZE
                    ? t('tableRestore.noBackup')
                    : t('tableRestore.noRecentBackup', {
                        limit: BACKUP_HISTORY_PAGE_SIZE,
                      })}
                </FieldDescription>
              ) : null}
              {history.isError ? (
                <ErrorText
                  error={history.error}
                  onRetry={() => void history.refetch()}
                />
              ) : null}
            </Field>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field>
                <FieldLabel htmlFor={`${id}-table`}>
                  {t('tableRestore.table')}
                </FieldLabel>
                <Input
                  id={`${id}-table`}
                  list={`${id}-tables`}
                  autoComplete="off"
                  spellCheck={false}
                  placeholder={EXAMPLE_TABLE}
                  value={tableName}
                  aria-invalid={problem !== null}
                  onChange={(event) => {
                    setTableName(event.target.value)
                  }}
                />
                <datalist id={`${id}-tables`}>
                  {tables.map((name) => (
                    <option key={name} value={name} />
                  ))}
                </datalist>
                <FieldDescription>
                  {schema.isPending
                    ? t('tableRestore.loading')
                    : schema.isError
                      ? t('tableRestore.listUnavailable', {
                          message: schema.error.message,
                        })
                      : schema.data.truncated
                        ? t('tableRestore.listTruncated')
                        : t('tableRestore.tableHint')}
                </FieldDescription>
              </Field>
              {schema.isError ? (
                <LoadError
                  error={schema.error}
                  onRetry={() => void schema.refetch()}
                />
              ) : null}
              <Field>
                <FieldLabel htmlFor={`${id}-new`}>
                  {t('tableRestore.newName')}
                </FieldLabel>
                <Input
                  id={`${id}-new`}
                  autoComplete="off"
                  spellCheck={false}
                  value={newName}
                  onChange={(event) => {
                    setNewName(event.target.value)
                  }}
                />
                <FieldDescription>
                  {t('tableRestore.newNameHint')}
                </FieldDescription>
              </Field>
            </div>
            {problem ? (
              <p role="alert" className="text-sm text-destructive">
                {t(`tableRestore.problem.${problem}`)}
              </p>
            ) : null}
            {planning.isError ? <ErrorText error={planning.error} /> : null}
            <EarlierRuns databaseName={databaseName} />
            <ModalFooter>
              <Button type="button" variant="outline" onClick={close}>
                {t('tableRestore.cancel')}
              </Button>
              <Button
                type="submit"
                disabled={
                  !backupId ||
                  tableName === '' ||
                  problem !== null ||
                  planning.isPending
                }
              >
                {planning.isPending
                  ? t('tableRestore.planning')
                  : t('tableRestore.showPlan')}
              </Button>
            </ModalFooter>
          </form>
        ) : null}

        {step === 'review' && plan ? (
          <div className="grid gap-4">
            {changed ? (
              <p role="alert" className="text-sm text-tone-warning">
                {changed}
              </p>
            ) : null}
            <PlanSummary plan={plan} />
            <Field>
              <FieldLabel htmlFor={`${id}-confirm`}>
                {t('tableRestore.confirm', { database: databaseName })}
              </FieldLabel>
              <Input
                id={`${id}-confirm`}
                autoComplete="off"
                spellCheck={false}
                value={confirmText}
                disabled={starting.isPending}
                onChange={(event) => {
                  setConfirmText(event.target.value)
                }}
              />
            </Field>
            {starting.isError ? <ErrorText error={starting.error} /> : null}
            {starting.isPending ? (
              <p role="status" className="text-sm">
                {t('tableRestore.starting')}
              </p>
            ) : null}
            <ModalFooter>
              <Button
                type="button"
                variant="outline"
                disabled={starting.isPending}
                onClick={() => {
                  planning.reset()
                  starting.reset()
                  setChanged(null)
                }}
              >
                {t('tableRestore.back')}
              </Button>
              <Button
                type="button"
                disabled={confirmText !== databaseName || starting.isPending}
                onClick={startRestore}
              >
                {t('tableRestore.start')}
              </Button>
            </ModalFooter>
          </div>
        ) : null}

        {step === 'result' ? (
          <div className="grid gap-3">
            <div role="status" className="grid gap-2 text-sm">
              {unclear ? (
                <>
                  <p className="font-medium text-destructive">
                    {t('tableRestore.unclear', {
                      copy: `${plan?.schema}.${plan?.new_table}`,
                    })}
                  </p>
                  <p>{unclear.message}</p>
                </>
              ) : lost ? (
                <p className="font-medium text-destructive">
                  {t('tableRestore.lost', {
                    copy: `${started?.schema}.${started?.new_table}`,
                  })}
                </p>
              ) : run ? (
                <ul>
                  <RunLine run={run} />
                </ul>
              ) : null}
              {succeededRun ? <p>{t('tableRestore.next')}</p> : null}
            </div>
            {busy ? (
              <>
                <Progress
                  value={null}
                  aria-label={t('tableRestore.progress')}
                  className="[&_[data-slot=progress-indicator]]:w-1/3 [&_[data-slot=progress-indicator]]:animate-pulse motion-reduce:[&_[data-slot=progress-indicator]]:animate-none"
                />
                <p className="text-sm text-muted-foreground">
                  {t('tableRestore.keepOpen')}
                </p>
              </>
            ) : null}
            {busy && followed.isError ? (
              <ErrorText error={followed.error} />
            ) : null}
            <ModalFooter>
              <Button type="button" variant="outline" onClick={close}>
                {t('tableRestore.close')}
              </Button>
              {succeededRun && run && onOpenTable ? (
                <Button
                  type="button"
                  onClick={() => {
                    onOpenTable(run.schema, run.new_table)
                    onClose()
                  }}
                >
                  {t('tableRestore.openTable')}
                </Button>
              ) : null}
            </ModalFooter>
          </div>
        ) : null}
      </ModalShell>
      <ConfirmDialog
        open={leaving || closeAsked}
        onOpenChange={(open) => {
          if (open) return
          setCloseAsked(false)
          if (blocker.status === 'blocked') blocker.reset()
        }}
        title={t('tableRestore.leaveTitle')}
        description={t('tableRestore.leaveBody')}
        confirmLabel={t('tableRestore.leave')}
        cancelLabel={t('tableRestore.stay')}
        onConfirm={() => {
          if (blocker.status === 'blocked') blocker.proceed()
          else onClose()
        }}
      />
    </>
  )
}

// ref: a0913af6d122
