import { useId, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useSetSmokeChecks } from '../../queries/deploySmoke'
import type { SmokeChecks, SmokeOnFailure } from '../../types/deploySmoke'

interface Row {
  id: number
  path: string
  status: string
  contains: string
}

/** SmokeChecksDialog edits the paths an app must answer after each deploy. */
export function SmokeChecksDialog({
  appName,
  saved,
  onClose,
}: {
  appName: string
  saved: SmokeChecks
  onClose: () => void
}) {
  const { t } = useTranslation('deploySafety')
  const id = useId()
  const save = useSetSmokeChecks(appName)
  // A first visit is there to turn the checks on.
  const [enabled, setEnabled] = useState(
    saved.enabled || saved.checks.length === 0,
  )
  const [rows, setRows] = useState<Row[]>(() =>
    (saved.checks.length > 0
      ? saved.checks
      : [{ path: '/', status: '200-399' }]
    ).map((c, i) => ({ contains: '', ...c, id: i })),
  )
  const nextId = useRef(rows.length)
  const [addedId, setAddedId] = useState<number>()
  const addButton = useRef<HTMLButtonElement>(null)
  const [onFailure, setOnFailure] = useState<SmokeOnFailure>(saved.on_failure)
  const [attempts, setAttempts] = useState(String(saved.attempts ?? ''))
  const [timeout, setTimeoutText] = useState(saved.timeout ?? '')
  const attemptsValid = attempts === '' || /^[1-9]\d*$/.test(attempts)

  function change(rowId: number, patch: Partial<Row>) {
    setRows(rows.map((r) => (r.id === rowId ? { ...r, ...patch } : r)))
  }

  function submit() {
    if (!attemptsValid) return
    save.mutate(
      {
        enabled,
        checks: rows
          .filter((r) => r.path.trim() !== '')
          .map((r) => ({
            path: r.path.trim(),
            status: r.status.trim(),
            ...(r.contains === '' ? {} : { contains: r.contains }),
          })),
        on_failure: onFailure,
        attempts: attempts === '' ? null : Number(attempts),
        timeout: timeout.trim() === '' ? null : timeout.trim(),
      },
      {
        onSuccess: () => {
          toast.add({ title: t('smoke.form.saved'), type: 'success' })
          onClose()
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('smoke.title')}
      subtitle={t('smoke.form.subtitle')}
      keepOpenOnOutsidePress
      focusBody
    >
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault()
          submit()
        }}
      >
        <Field orientation="horizontal">
          <FieldLabel htmlFor={`${id}-enabled`}>
            {t('smoke.form.enabled')}
          </FieldLabel>
          <Switch
            id={`${id}-enabled`}
            checked={enabled}
            onCheckedChange={setEnabled}
          />
        </Field>
        <fieldset className="space-y-2">
          <legend className="mb-1.5 text-sm font-medium">
            {t('smoke.form.paths')}
          </legend>
          {rows.map((row, i) => (
            <div key={row.id} className="flex flex-wrap items-center gap-2">
              <Input
                autoFocus={row.id === addedId}
                className="min-w-0 flex-1 font-mono"
                aria-label={t('smoke.form.path', { n: i + 1 })}
                placeholder="/health"
                value={row.path}
                onChange={(e) => {
                  change(row.id, { path: e.target.value })
                }}
              />
              <Input
                className="w-28 shrink-0 font-mono"
                aria-label={t('smoke.form.status', { n: i + 1 })}
                placeholder="200-399"
                value={row.status}
                onChange={(e) => {
                  change(row.id, { status: e.target.value })
                }}
              />
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={t('smoke.form.remove', { n: i + 1 })}
                onClick={() => {
                  // The pressed button unmounts, so hand focus to a stable one.
                  flushSync(() => {
                    setRows(rows.filter((r) => r.id !== row.id))
                  })
                  addButton.current?.focus()
                }}
              >
                <XGlassIcon className="size-4" aria-hidden="true" />
              </Button>
              <Input
                className="basis-full font-mono"
                aria-label={t('smoke.form.contains', { n: i + 1 })}
                aria-describedby={`${id}-contains-hint`}
                placeholder={t('smoke.form.containsPlaceholder')}
                maxLength={256}
                value={row.contains}
                onChange={(e) => {
                  change(row.id, { contains: e.target.value })
                }}
              />
            </div>
          ))}
          <Button
            ref={addButton}
            type="button"
            variant="outline"
            size="sm"
            disabled={rows.length >= saved.effective.max_checks}
            onClick={() => {
              const rowId = nextId.current++
              setAddedId(rowId)
              setRows([
                ...rows,
                { id: rowId, path: '', status: '200-399', contains: '' },
              ])
            }}
          >
            <PlusGlassIcon className="size-4" aria-hidden="true" />
            {t('smoke.form.add')}
          </Button>
          <p className="text-xs text-muted-foreground">
            {t('smoke.form.pathsHint', { max: saved.effective.max_checks })}
          </p>
          <p
            id={`${id}-contains-hint`}
            className="text-xs text-muted-foreground"
          >
            {t('smoke.form.containsHint')}
          </p>
        </fieldset>
        <Field>
          <FieldLabel htmlFor={`${id}-action`}>
            {t('smoke.form.onFailure')}
          </FieldLabel>
          <NativeSelect
            id={`${id}-action`}
            value={onFailure}
            onChange={(e) => {
              setOnFailure(
                e.target.value === 'rollback' ? 'rollback' : 'notify',
              )
            }}
          >
            <option value="notify">{t('smoke.form.notify')}</option>
            <option value="rollback">{t('smoke.form.rollback')}</option>
          </NativeSelect>
          <FieldDescription className="text-xs">
            {t('smoke.form.onFailureHint')}
          </FieldDescription>
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field data-invalid={!attemptsValid}>
            <FieldLabel htmlFor={`${id}-attempts`}>
              {t('smoke.form.attempts')}
            </FieldLabel>
            <Input
              id={`${id}-attempts`}
              inputMode="numeric"
              aria-invalid={!attemptsValid}
              placeholder={t('smoke.form.default')}
              value={attempts}
              onChange={(e) => {
                setAttempts(e.target.value.trim())
              }}
            />
            <FieldDescription className="text-xs">
              {t('smoke.form.attemptsHint', {
                interval: saved.effective.interval,
              })}
            </FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-timeout`}>
              {t('smoke.form.timeout')}
            </FieldLabel>
            <Input
              id={`${id}-timeout`}
              placeholder={t('smoke.form.default')}
              value={timeout}
              onChange={(e) => {
                setTimeoutText(e.target.value)
              }}
            />
            <FieldDescription className="text-xs">
              {t('smoke.form.timeoutHint')}
            </FieldDescription>
          </Field>
        </div>
        {save.isError ? (
          <p role="alert" className="text-sm text-tone-danger">
            {save.error.message}
          </p>
        ) : null}
        <ModalFooter status={t('smoke.form.nextDeploy')}>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('smoke.form.cancel')}
          </Button>
          <Button type="submit" disabled={save.isPending || !attemptsValid}>
            {save.isPending ? t('smoke.form.saving') : t('smoke.form.save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}
