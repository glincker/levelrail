import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import {
  useComparableDatabases,
  useSchemaCompare,
} from '../../../queries/schemaCompare'
import { SchemaDiffResult } from './SchemaDiffResult'

function DatabaseSelect({
  label,
  value,
  exclude,
  names,
  onChange,
}: Readonly<{
  label: string
  value: string
  exclude: string
  names: readonly string[]
  onChange: (name: string) => void
}>) {
  const { t } = useTranslation('schemaCompare')
  const id = useId()
  return (
    <div className="grid min-w-0 gap-1 text-sm">
      <label htmlFor={id}>{label}</label>
      <NativeSelect
        id={id}
        value={value}
        onChange={(e) => {
          onChange(e.target.value)
        }}
      >
        <option value="">{t('choose')}</option>
        {names
          .filter((n) => n !== exclude)
          .map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
      </NativeSelect>
    </div>
  )
}

/** SchemaCompareDrawer compares any two PostgreSQL databases; nothing is ever run on them. */
export function SchemaCompareDrawer({
  initialDatabase = '',
  initialWith = '',
  onClose,
}: Readonly<{
  initialDatabase?: string
  initialWith?: string
  onClose: () => void
}>) {
  const { t } = useTranslation('schemaCompare')
  const { t: td } = useTranslation('dbBranches')
  const [database, setDatabase] = useState(initialDatabase)
  const [other, setOther] = useState(initialWith)
  const list = useComparableDatabases()
  const diff = useSchemaCompare(database, other)
  const names = list.data ?? []

  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent className="overflow-y-auto sm:max-w-2xl">
        <SheetHeader>
          <SheetTitle>{t('title')}</SheetTitle>
          <SheetDescription>{t('description')}</SheetDescription>
        </SheetHeader>
        <div className="space-y-4 px-4 pb-4">
          {list.isLoading ? (
            <Skeleton className="h-14 w-full" />
          ) : list.error ? (
            <Alert variant="destructive">
              <AlertDescription>
                {t('listFailed', { error: list.error.message })}
              </AlertDescription>
            </Alert>
          ) : names.length < 2 ? (
            <Alert>
              <AlertDescription>{t('tooFew')}</AlertDescription>
            </Alert>
          ) : (
            <div className="grid items-end gap-2 sm:grid-cols-[1fr_auto_1fr]">
              <DatabaseSelect
                label={t('database')}
                value={database}
                exclude={other}
                names={names}
                onChange={setDatabase}
              />
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={!database && !other}
                onClick={() => {
                  setDatabase(other)
                  setOther(database)
                }}
              >
                {t('swap')}
              </Button>
              <DatabaseSelect
                label={t('with')}
                value={other}
                exclude={database}
                names={names}
                onChange={setOther}
              />
            </div>
          )}
          {diff.isLoading ? (
            <Skeleton className="h-32 w-full" />
          ) : diff.error ? (
            <Alert variant="destructive">
              <AlertDescription>
                {td('schemaDiff.loadFailed', { error: diff.error.message })}
              </AlertDescription>
            </Alert>
          ) : diff.data ? (
            <>
              <p className="text-sm break-words">
                {t('direction', { database, with: other })}
              </p>
              <SchemaDiffResult result={diff.data} />
            </>
          ) : null}
        </div>
      </SheetContent>
    </Sheet>
  )
}
