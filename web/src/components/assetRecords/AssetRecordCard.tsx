import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button, buttonVariants } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  ASSET_CSV_URL,
  ASSET_FIELDS,
  useAssetRecords,
  useImportAssetRecords,
  useSaveAssetRecord,
  type AssetField,
  type AssetFields,
  type AssetKind,
  type AssetRecord,
} from '../../queries/assetRecords'

const DATE_FIELDS: readonly AssetField[] = ['purchased_on', 'warranty_until']

function Editor({
  record,
  onDone,
}: Readonly<{ record: AssetRecord; onDone: () => void }>) {
  const { t } = useTranslation('assetRecords')
  const fileId = useId()
  const save = useSaveAssetRecord(record.kind, record.id)
  const upload = useImportAssetRecords()
  const [form, setForm] = useState<AssetFields>(() =>
    Object.fromEntries(ASSET_FIELDS.map((f) => [f, record[f] ?? ''])),
  )

  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate(form, { onSuccess: onDone })
  }

  return (
    <form onSubmit={submit} className="flex flex-col gap-3">
      <div className="grid gap-3 sm:grid-cols-2">
        {ASSET_FIELDS.map((f) => (
          <Field key={f}>
            <FieldLabel>{t(`field.${f}`)}</FieldLabel>
            <Input
              type={DATE_FIELDS.includes(f) ? 'date' : 'text'}
              maxLength={120}
              autoComplete="off"
              value={form[f] ?? ''}
              onChange={(e) =>
                setForm((prev) => ({ ...prev, [f]: e.target.value }))
              }
            />
          </Field>
        ))}
      </div>
      {save.error ? <FieldError>{save.error.message}</FieldError> : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" size="sm" disabled={save.isPending}>
          {t('save')}
        </Button>
        <Button type="button" size="sm" variant="outline" onClick={onDone}>
          {t('cancel')}
        </Button>
        <span className="ml-auto text-xs text-muted-foreground">
          {t('allRecords')}
        </span>
        <a
          href={ASSET_CSV_URL}
          download
          className={buttonVariants({ size: 'sm', variant: 'ghost' })}
        >
          {t('export')}
        </a>
        <label
          htmlFor={fileId}
          className={cn(
            buttonVariants({ size: 'sm', variant: 'ghost' }),
            'cursor-pointer has-focus-visible:ring-2 has-focus-visible:ring-ring',
          )}
        >
          {t('import')}
          <input
            id={fileId}
            type="file"
            accept=".csv,text/csv"
            className="sr-only"
            disabled={upload.isPending}
            onChange={(e) => {
              const file = e.target.files?.[0]
              e.target.value = ''
              if (file) upload.mutate(file, { onSuccess: onDone })
            }}
          />
        </label>
      </div>
      {upload.error ? <FieldError>{upload.error.message}</FieldError> : null}
    </form>
  )
}

function Values({
  record,
  filled,
}: Readonly<{ record: AssetRecord; filled: readonly AssetField[] }>) {
  const { t } = useTranslation('assetRecords')
  if (filled.length === 0) {
    return <p className="text-xs text-muted-foreground">{t('empty')}</p>
  }
  return (
    <dl className="grid grid-cols-2 gap-x-4 gap-y-1 text-sm sm:grid-cols-3">
      {filled.map((f) => (
        <div key={f} className="min-w-0">
          <dt className="text-xs text-muted-foreground">{t(`field.${f}`)}</dt>
          <dd className="wrap-anywhere">{record[f]}</dd>
        </div>
      ))}
    </dl>
  )
}

/** Renders nothing for callers who may not read asset records. */
export function AssetRecordCard({
  kind,
  id,
}: Readonly<{ kind: AssetKind; id: string }>) {
  const { t } = useTranslation('assetRecords')
  const { data } = useAssetRecords(useIsRoot())
  const [editing, setEditing] = useState(false)
  const record = data?.items.find((r) => r.kind === kind && r.id === id)
  if (!record) return null
  const filled = ASSET_FIELDS.filter((f) => record[f])
  return (
    <section
      aria-label={t('title')}
      className="flex flex-col gap-2 rounded-lg p-3 ring-1 ring-border"
    >
      <header className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-semibold">{t('title')}</h3>
        {record.warranty_status ? (
          <span
            className={cn(
              'text-xs font-medium',
              record.warranty_status === 'ended'
                ? 'text-tone-danger'
                : 'text-tone-warning',
            )}
          >
            {t(`warranty.${record.warranty_status}`, {
              date: record.warranty_until,
            })}
          </span>
        ) : null}
        {editing ? null : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="ml-auto"
            onClick={() => setEditing(true)}
          >
            {t(filled.length > 0 ? 'edit' : 'add')}
          </Button>
        )}
      </header>
      {editing ? (
        <Editor record={record} onDone={() => setEditing(false)} />
      ) : (
        <Values record={record} filled={filled} />
      )}
    </section>
  )
}

// ref: c98169dfe4f2
