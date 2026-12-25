import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatBytes } from '../../lib/format'
import {
  useStartCollationRebuild,
  type CollationCheck,
} from '../../queries/databaseCollation'

function Choice({
  checked,
  onChange,
  children,
}: Readonly<{
  checked: boolean
  onChange: (checked: boolean) => void
  children: string
}>) {
  const id = useId()
  return (
    <div className="flex items-start gap-2">
      <Checkbox
        id={id}
        className="mt-0.5"
        checked={checked}
        onCheckedChange={onChange}
      />
      <Label htmlFor={id} className="font-normal">
        {children}
      </Label>
    </div>
  )
}

// Shows the versions and indexes first. The start is bound to exactly this plan.
export function CollationRebuildDialog({
  check,
  reload,
  onClose,
}: Readonly<{
  check: CollationCheck
  reload: () => Promise<unknown>
  onClose: () => void
}>) {
  const { t } = useTranslation('databaseCollation')
  const id = useId()
  const start = useStartCollationRebuild(check.database)
  const [confirmText, setConfirmText] = useState('')
  const [blocking, setBlocking] = useState(false)
  const [leftovers, setLeftovers] = useState(false)
  const [changed, setChanged] = useState(false)
  const ready =
    confirmText === check.database && check.can_rebuild && !start.isPending

  function submit() {
    if (!ready) return
    setChanged(false)
    start.mutate(
      {
        plan_hash: check.plan_hash,
        confirm: confirmText,
        allow_blocking: blocking,
        remove_leftovers: leftovers,
      },
      {
        onSuccess: onClose,
        // A changed plan is shown and confirmed again, never started for the reader.
        onError: (error) => {
          if (!('code' in error) || error.code !== 'plan_changed') return
          setConfirmText('')
          setChanged(true)
          void reload()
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
      keepOpenOnOutsidePress
      size="md"
      title={t('dialogTitle', { database: check.database })}
      subtitle={t('dialogSubtitle')}
      focusBody
    >
      <form
        className="grid gap-4 text-sm"
        onSubmit={(event) => {
          event.preventDefault()
          submit()
        }}
      >
        <div className="overflow-x-auto">
          <table className="w-full text-start">
            <thead className="text-xs text-muted-foreground">
              <tr>
                <th className="py-1 pe-3 text-start font-medium">
                  {t('column.database')}
                </th>
                <th className="py-1 pe-3 text-start font-medium">
                  {t('column.recorded')}
                </th>
                <th className="py-1 pe-3 text-start font-medium">
                  {t('column.actual')}
                </th>
                <th className="py-1 text-end font-medium">
                  {t('column.indexes')}
                </th>
              </tr>
            </thead>
            <tbody>
              {check.databases.map((d) => (
                <tr key={d.name} className="border-t">
                  <td className="py-1 pe-3 font-mono break-all">{d.name}</td>
                  <td className="py-1 pe-3">
                    {d.recorded || t('unknownVersion')}
                  </td>
                  <td className="py-1 pe-3">
                    {d.actual || t('unknownVersion')}
                  </td>
                  <td className="py-1 text-end tabular-nums">{d.indexes}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {check.rebuild.length > 0 ? (
          <ul className="max-h-48 divide-y overflow-y-auto rounded-md border">
            {check.rebuild.map((i) => (
              <li
                key={`${i.database}/${i.schema}.${i.index}`}
                className="flex gap-3 px-3 py-1.5"
              >
                <span className="min-w-0 flex-1 font-mono text-xs break-all">
                  {i.database}: {i.schema}.{i.index}
                </span>
                <span className="shrink-0 text-xs text-muted-foreground">
                  {formatBytes(i.bytes)}
                </span>
              </li>
            ))}
          </ul>
        ) : null}
        <ul className="grid list-disc gap-1 ps-5">
          {check.truncated ? <li>{t('truncated')}</li> : null}
          <li>{t('online')}</li>
          <li>{t('waits')}</li>
          <li>{t('schemaChanges')}</li>
          {check.need_bytes > 0 ? (
            <li>
              {t('disk', {
                need: formatBytes(check.need_bytes),
                free: formatBytes(check.free_bytes),
              })}
            </li>
          ) : null}
          {check.read_copies > 0 ? (
            <li>{t('readCopies', { n: check.read_copies })}</li>
          ) : null}
        </ul>
        {check.blocking > 0 ? (
          <Choice checked={blocking} onChange={setBlocking}>
            {t('allowBlocking', { n: check.blocking })}
          </Choice>
        ) : null}
        {check.leftovers > 0 ? (
          <Choice checked={leftovers} onChange={setLeftovers}>
            {t('removeLeftovers', { n: check.leftovers })}
          </Choice>
        ) : null}
        <Field>
          <FieldLabel htmlFor={`${id}-confirm`}>
            {t('confirm', { database: check.database })}
          </FieldLabel>
          <Input
            id={`${id}-confirm`}
            autoComplete="off"
            spellCheck={false}
            value={confirmText}
            disabled={start.isPending}
            onChange={(event) => {
              setConfirmText(event.target.value)
            }}
          />
        </Field>
        {changed ? (
          <p role="alert" className="text-tone-warning">
            {t('planChanged')}
          </p>
        ) : start.isError ? (
          <p role="alert" className="text-destructive">
            {start.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button type="submit" disabled={!ready}>
            {start.isPending ? t('starting') : t('rebuild')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 05a5520c1d96
