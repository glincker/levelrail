import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import { useTextFilePick } from '../../hooks/useTextFilePick'
import { CSV_DELIMITERS, guessDelimiter } from '../../lib/csvDelimiter'
import {
  useCsvImport,
  type CsvImportOptions,
  type CsvImportResult,
} from '../../queries/databaseCsvImport'

const DELIMITER_KEY: Record<string, string> = {
  ',': 'delimiter.comma',
  ';': 'delimiter.semicolon',
  '\t': 'delimiter.tab',
  '|': 'delimiter.pipe',
}

// Matches the server's default APP_DB_CSV_IMPORT_MAX_BYTES.
const CSV_MAX_BYTES =
  Number(import.meta.env.VITE_CSV_IMPORT_MAX_BYTES) || 5 * 1048576

export interface CsvImportDialogProps {
  databaseName: string
  schema: string
  table: string
  onClose: () => void
}

/** Picks a CSV file, shows how it matches the table, then imports it. The server parses and checks the file. */
export function CsvImportDialog({
  databaseName,
  schema,
  table,
  onClose,
}: Readonly<CsvImportDialogProps>) {
  const { t } = useTranslation('dbCsvImport')
  const review = useCsvImport(databaseName, schema, table)
  const apply = useCsvImport(databaseName, schema, table)
  const [options, setOptions] = useState<CsvImportOptions | null>(null)
  const [plan, setPlan] = useState<CsvImportResult | null>(null)
  const picker = useTextFilePick()
  const busy = review.isPending || apply.isPending
  const mapping = options?.columns ?? {}
  const matched = Object.values(mapping).filter((to) => to !== '').length

  // A new file, delimiter or header changes the file's columns, so the match starts over.
  function check(next: CsvImportOptions) {
    const fresh = { ...next, columns: undefined }
    setOptions(fresh)
    setPlan(null)
    apply.reset()
    review.mutate(
      { options: fresh, dryRun: true },
      {
        onSuccess: (result) => {
          setPlan(result)
          setOptions({ ...fresh, columns: result.columns })
        },
      },
    )
  }

  async function pick(file: File | undefined) {
    const csv = await picker.read(file, CSV_MAX_BYTES)
    if (csv === null) return
    check({
      csv,
      delimiter: guessDelimiter(csv),
      no_header: options?.no_header ?? false,
      empty_text: options?.empty_text ?? false,
    })
  }

  function match(from: string, to: string) {
    if (!options) return
    // One table column takes one file column: picking it again moves it.
    const columns = Object.fromEntries(
      Object.entries(mapping).map(([k, v]) => [k, v === to ? '' : v]),
    )
    apply.reset()
    setOptions({ ...options, columns: { ...columns, [from]: to } })
  }

  function run() {
    if (!options) return
    apply.mutate(
      { options, dryRun: false },
      {
        onSuccess: (result) => {
          toast.add({
            title:
              result.inserted === undefined
                ? t('doneUnknown')
                : t('done', { count: result.inserted }),
            type: 'success',
          })
          onClose()
        },
      },
    )
  }

  const error = apply.error ?? review.error
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !apply.isPending) onClose()
      }}
      keepOpenOnOutsidePress
      size="lg"
      title={t('title')}
      subtitle={`${schema}.${table}`}
      focusBody
    >
      <div className="grid gap-4">
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="csv-file">{t('file')}</Label>
            <Input
              id="csv-file"
              type="file"
              accept=".csv,.tsv,.txt,text/csv"
              disabled={busy}
              onChange={(e) => {
                void pick(e.target.files?.[0])
              }}
            />
          </div>
          {options ? (
            <div className="space-y-1.5">
              <Label htmlFor="csv-delimiter">{t('delimiter.label')}</Label>
              <NativeSelect
                id="csv-delimiter"
                className="w-full"
                value={options.delimiter}
                disabled={busy}
                onChange={(e) => {
                  check({ ...options, delimiter: e.target.value })
                }}
              >
                {CSV_DELIMITERS.map((d) => (
                  <option key={d} value={d}>
                    {t(DELIMITER_KEY[d] ?? 'delimiter.comma')}
                  </option>
                ))}
              </NativeSelect>
            </div>
          ) : null}
        </div>
        {options ? (
          <div className="flex flex-wrap gap-x-6 gap-y-2 text-sm">
            <label className="flex items-center gap-2">
              <Checkbox
                checked={!options.no_header}
                disabled={busy}
                onCheckedChange={(on) => {
                  check({ ...options, no_header: !on })
                }}
              />
              {t('header')}
            </label>
            <label className="flex items-center gap-2">
              <Checkbox
                checked={!options.empty_text}
                disabled={busy}
                onCheckedChange={(on) => {
                  setOptions({ ...options, empty_text: !on })
                }}
              />
              {t('emptyNull')}
            </label>
          </div>
        ) : null}
        {picker.error || error ? (
          <p role="alert" className="text-sm wrap-anywhere text-destructive">
            {error ? error.message : picker.error}
          </p>
        ) : null}
        {plan ? (
          <div className="overflow-x-auto rounded-md border">
            <table className="w-full text-left text-xs">
              <caption className="sr-only">{t('preview')}</caption>
              <thead className="bg-muted/40">
                <tr>
                  {plan.file_columns.map((from) => (
                    <th
                      key={from}
                      scope="col"
                      className="min-w-36 space-y-1.5 p-2 align-top font-medium"
                    >
                      <span className="block wrap-anywhere">{from}</span>
                      <NativeSelect
                        className="w-full"
                        aria-label={t('fills', { column: from })}
                        value={mapping[from] ?? ''}
                        disabled={busy}
                        onChange={(e) => {
                          match(from, e.target.value)
                        }}
                      >
                        <option value="">{t('skip')}</option>
                        {plan.table_columns.map((to) => (
                          <option key={to} value={to}>
                            {to}
                          </option>
                        ))}
                      </NativeSelect>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {(plan.sample ?? []).map((row, i) => (
                  <tr key={i} className="border-t">
                    {row.map((value, j) => (
                      <td
                        key={plan.file_columns[j]}
                        className="p-2 align-top font-mono wrap-anywhere"
                      >
                        {value}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}
        <ModalFooter
          status={
            plan
              ? matched > 0
                ? t('status', { count: plan.rows })
                : t('noMatch')
              : t('hint')
          }
        >
          <Button
            type="button"
            variant="outline"
            disabled={apply.isPending}
            onClick={onClose}
          >
            {t('cancel')}
          </Button>
          <Button
            type="button"
            disabled={!plan || matched === 0 || busy}
            onClick={run}
          >
            {apply.isPending
              ? t('importing')
              : t('import', { count: plan?.rows ?? 0 })}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

/** Opens the import; lives here so readers never load it. */
export function CsvImportButton(
  props: Readonly<Omit<CsvImportDialogProps, 'onClose'>>,
) {
  const { t } = useTranslation('dbCsvImport')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('title')}
      </Button>
      {open ? (
        <CsvImportDialog
          {...props}
          onClose={() => {
            setOpen(false)
          }}
        />
      ) : null}
    </>
  )
}
