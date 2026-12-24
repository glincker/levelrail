import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { CodeBlock } from '@/components/ui/code-block'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { ApiError } from '../../lib/apiError'
import { useWriteUnlock } from '../../hooks/useWriteUnlock'
import { useUnsavedGuard } from '../../hooks/useUnsavedGuard'
import {
  findPending,
  mergeChange,
  toRecord,
  type RowRecord,
} from '../../lib/rowEdit'
import {
  useRowEdit,
  type RowChange,
  type RowEditResult,
  type RowEditState,
} from '../../queries/databaseRowEdit'
import type { DbCell } from '../../types/databaseViewer'
import type { GridColumn } from './explorer/DataGrid'

function RowForm({
  columns,
  original,
  initial,
  onSave,
  onClose,
}: Readonly<{
  columns: GridColumn[]
  /** Missing for a new row: untouched columns then take their default. */
  original?: RowRecord
  initial: RowRecord
  onSave: (values: RowRecord, original?: RowRecord) => void
  onClose: () => void
}>) {
  const { t } = useTranslation('dbRowEdit')
  const { t: tGrid } = useTranslation('databases')
  const [values, setValues] = useState<RowRecord>(initial)
  // A page refresh behind the form must not change what the edit is checked against.
  const [base] = useState(original)
  const set = (column: string, value: DbCell) => {
    setValues((v) => ({ ...v, [column]: value }))
  }
  const clear = (column: string) => {
    setValues((v) =>
      Object.fromEntries(Object.entries(v).filter(([k]) => k !== column)),
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={onClose}
      keepOpenOnOutsidePress
      size="md"
      title={original ? t('form.editTitle') : t('form.addTitle')}
      subtitle={original ? undefined : t('form.addHint')}
      focusBody
    >
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          onSave(values, base)
        }}
      >
        {columns.map((col) => {
          const touched = col.name in values
          const value = values[col.name] ?? null
          const isNull = touched && value === null
          return (
            <div key={col.name} className="space-y-1">
              <div className="flex flex-wrap items-center gap-2 text-xs">
                <label
                  htmlFor={`row-edit-${col.name}`}
                  className="font-medium wrap-anywhere"
                >
                  {col.name}
                </label>
                <span className="text-muted-foreground">{col.type}</span>
                <span className="ml-auto flex items-center gap-3">
                  {!original && touched ? (
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        clear(col.name)
                      }}
                    >
                      {t('form.useDefault')}
                    </Button>
                  ) : null}
                  <label className="flex items-center gap-1.5">
                    <Checkbox
                      checked={isNull}
                      aria-label={t('form.setNull', { column: col.name })}
                      onCheckedChange={(on) => {
                        set(col.name, on ? null : '')
                      }}
                    />
                    {tGrid('viewer.grid.null')}
                  </label>
                </span>
              </div>
              <Textarea
                id={`row-edit-${col.name}`}
                rows={1}
                className="max-h-48 min-h-9 font-mono"
                spellCheck={false}
                autoComplete="off"
                disabled={isNull}
                placeholder={touched ? undefined : t('form.default')}
                value={value ?? ''}
                onChange={(e) => {
                  set(col.name, e.target.value)
                }}
              />
            </div>
          )
        })}
        <ModalFooter status={t('form.status')}>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="submit"
            disabled={!original && Object.keys(values).length === 0}
          >
            {t('form.save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

function CellText({ value }: Readonly<{ value: DbCell | undefined }>) {
  const { t } = useTranslation('databases')
  if (value === null || value === undefined) {
    return (
      <span className="italic text-muted-foreground">
        {t('viewer.grid.null')}
      </span>
    )
  }
  return <span className="wrap-anywhere">{value === '' ? '""' : value}</span>
}

function ChangeItem({
  change,
  keys,
  busy,
  onDrop,
}: Readonly<{
  change: RowChange
  keys: string[]
  busy: boolean
  onDrop: () => void
}>) {
  const { t } = useTranslation('dbRowEdit')
  const { op, original, values } = change
  return (
    <li className="space-y-1.5 rounded-md border p-2.5 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant={op === 'delete' ? 'destructive' : 'muted'}>
          {t(`op.${op}`)}
        </Badge>
        {original ? (
          <span className="font-mono wrap-anywhere">
            {keys.map((k) => `${k} = ${original[k] ?? 'NULL'}`).join(', ')}
          </span>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="ml-auto"
          disabled={busy}
          onClick={onDrop}
        >
          {t('review.drop')}
        </Button>
      </div>
      {values ? (
        <dl className="space-y-1 font-mono">
          {Object.entries(values).map(([column, value]) => (
            <div key={column} className="flex flex-wrap gap-x-2">
              <dt className="text-muted-foreground">{column}</dt>
              <dd className="flex min-w-0 flex-wrap gap-x-2">
                {original ? (
                  <>
                    <del className="text-muted-foreground">
                      <CellText value={original[column]} />
                    </del>
                    <span aria-hidden="true">{'->'}</span>
                  </>
                ) : null}
                <ins className="no-underline">
                  <CellText value={value} />
                </ins>
              </dd>
            </div>
          ))}
        </dl>
      ) : null}
    </li>
  )
}

function ReviewWarning({ children }: Readonly<{ children: ReactNode }>) {
  return (
    <p className="flex items-start gap-2 text-sm text-tone-warning">
      <TriangleAlertGlassIcon className="size-5 shrink-0" aria-hidden="true" />
      {children}
    </p>
  )
}

/** Opens the row form from the detail drawer; lives here so readers never load it. */
export function EditRowButton({ onClick }: Readonly<{ onClick: () => void }>) {
  const { t } = useTranslation('dbRowEdit')
  return (
    <Button type="button" size="sm" onClick={onClick}>
      {t('edit')}
    </Button>
  )
}

export interface RowEditsProps {
  databaseName: string
  schema: string
  table: string
  columns: GridColumn[]
  rows: DbCell[][]
  selected: ReadonlySet<number>
  /** A row of the page to edit, 'new' for an added row, or null. */
  editing: number | 'new' | null
  onEditingChange: (next: number | 'new' | null) => void
  state: RowEditState
  onStateChange: (next: RowEditState) => void
}

/** Pending changes bar, the row form, the review step and undo of one table. The server still enforces writes. */
export function RowEdits({
  databaseName,
  schema,
  table,
  columns,
  rows,
  selected,
  editing,
  onEditingChange,
  state,
  onStateChange,
}: Readonly<RowEditsProps>) {
  const { t } = useTranslation('dbRowEdit')
  const { unlocked } = useWriteUnlock(databaseName)
  const { pending, undo } = state
  const [open, setOpen] = useState(false)
  const [plan, setPlan] = useState<RowEditResult | null>(null)
  const review = useRowEdit(databaseName, schema, table)
  const apply = useRowEdit(databaseName, schema, table)
  const guard = useUnsavedGuard(pending.length > 0)
  const busy = apply.isPending || review.isPending

  const names = columns.map((c) => c.name)
  const keys = columns.filter((c) => c.primaryKey).map((c) => c.name)
  const row = typeof editing === 'number' ? rows[editing] : undefined
  const original = row ? toRecord(names, row) : undefined

  function setPending(next: RowChange[]) {
    onStateChange({ pending: next, undo })
  }

  function check(changes: RowChange[]) {
    setPlan(null)
    apply.reset()
    review.mutate({ changes, dryRun: true }, { onSuccess: setPlan })
  }

  function run(changes: RowChange[], isUndo: boolean) {
    apply.mutate(
      { changes, dryRun: false },
      {
        onSuccess: (result) => {
          onStateChange({
            pending: isUndo ? pending : [],
            undo: isUndo ? [] : (result.undo ?? []),
          })
          setOpen(false)
        },
      },
    )
  }

  if (keys.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('noKey')}</p>
  }

  const error = apply.error ?? review.error
  const conflict = error instanceof ApiError && error.code === 'row_changed'
  const problem = error ? (
    <div role="alert" className="space-y-1 text-sm text-destructive">
      <p>{error.message}</p>
      {conflict ? <p>{t('conflictHint')}</p> : null}
    </div>
  ) : null
  return (
    <div className="space-y-2">
      {guard}
      <div
        role="group"
        aria-label={t('label')}
        className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/40 px-3 py-1.5 text-xs"
      >
        <span aria-live="polite">
          {pending.length > 0
            ? t('pending', { count: pending.length })
            : undo.length > 0
              ? t('applied')
              : t('hint')}
        </span>
        <span className="ml-auto flex flex-wrap items-center gap-2">
          {undo.length > 0 ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!unlocked || busy}
              onClick={() => {
                run(undo, true)
              }}
            >
              {t('undo')}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!unlocked || busy}
            onClick={() => {
              onEditingChange('new')
            }}
          >
            {t('add')}
          </Button>
          {selected.size > 0 ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={!unlocked || busy}
              onClick={() => {
                let next = pending
                for (const i of selected) {
                  const cells = rows[i]
                  if (cells) {
                    next = mergeChange(next, {
                      op: 'delete',
                      original: toRecord(names, cells),
                    })
                  }
                }
                setPending(next)
              }}
            >
              {t('delete', { count: selected.size })}
            </Button>
          ) : null}
          {pending.length > 0 ? (
            <>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={busy}
                onClick={() => {
                  setPending([])
                }}
              >
                {t('discard')}
              </Button>
              <Button
                type="button"
                size="sm"
                disabled={!unlocked || busy}
                onClick={() => {
                  setOpen(true)
                  check(pending)
                }}
              >
                {t('review.open')}
              </Button>
            </>
          ) : null}
        </span>
      </div>
      {undo.length > 0 ? (
        <p className="text-xs text-muted-foreground">{t('undoNote')}</p>
      ) : null}
      {!unlocked ? (
        <p className="text-xs text-muted-foreground">{t('locked')}</p>
      ) : null}
      {open ? null : problem}

      {editing === 'new' || original ? (
        <RowForm
          key={String(editing)}
          columns={columns}
          original={original}
          initial={
            original
              ? { ...original, ...findPending(pending, original)?.values }
              : {}
          }
          onClose={() => {
            onEditingChange(null)
          }}
          onSave={(values, base) => {
            setPending(
              mergeChange(
                pending,
                base
                  ? { op: 'update', original: base, values }
                  : { op: 'insert', values },
              ),
            )
            onEditingChange(null)
          }}
        />
      ) : null}

      <ModalShell
        open={open}
        onOpenChange={(next) => {
          if (!apply.isPending) setOpen(next)
        }}
        size="lg"
        title={t('review.title')}
        subtitle={`${schema}.${table}`}
        focusBody
      >
        <div className="grid gap-3">
          {plan?.referenced_by ? (
            <ReviewWarning>
              {t('review.referenced', { tables: plan.referenced_by })}
            </ReviewWarning>
          ) : null}
          {plan?.no_undo ? (
            <ReviewWarning>{t('review.noUndo')}</ReviewWarning>
          ) : null}
          <ul className="space-y-2">
            {pending.map((change, i) => (
              <ChangeItem
                key={i}
                change={change}
                keys={keys}
                busy={busy}
                onDrop={() => {
                  const next = pending.filter((_, j) => j !== i)
                  setPending(next)
                  if (next.length === 0) setOpen(false)
                  else check(next)
                }}
              />
            ))}
          </ul>
          {review.isPending ? <Skeleton className="h-24 w-full" /> : null}
          {plan ? (
            <CodeBlock
              code={plan.statements.map((s) => `${s};`).join('\n\n')}
              label={t('review.sql')}
              wrap
              maxHeight="md"
            />
          ) : null}
          {problem}
          <ModalFooter status={t('review.status')}>
            <Button
              type="button"
              variant="outline"
              disabled={apply.isPending}
              onClick={() => {
                setOpen(false)
              }}
            >
              {t('cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={!plan || !unlocked || busy}
              onClick={() => {
                run(pending, false)
              }}
            >
              {t('review.apply', { count: pending.length })}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </div>
  )
}
