import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { ApiError } from '@/lib/apiError'
import {
  useBranchSchemaDiff,
  type BranchResource,
} from '../../../queries/databaseBranches'
import { SchemaDiffResult } from './SchemaDiffResult'

/** SchemaDiffDrawer shows what one branch changed against its parent, with a migration to review. */
export function SchemaDiffDrawer({
  database,
  branch,
  branches,
  onClose,
}: Readonly<{
  database: string
  branch: string | null
  branches: BranchResource[]
  onClose: () => void
}>) {
  const { t } = useTranslation('dbBranches')
  const [against, setAgainst] = useState('')
  const diff = useBranchSchemaDiff(database, branch ?? '', against, !!branch)
  const options = branches.filter((b) => b.name !== branch)
  const notReady = diff.error instanceof ApiError && diff.error.status === 409

  return (
    <Sheet
      open={!!branch}
      onOpenChange={(open) => {
        if (!open) {
          setAgainst('')
          onClose()
        }
      }}
    >
      <SheetContent className="overflow-y-auto sm:max-w-2xl">
        <SheetHeader>
          <SheetTitle>{t('schemaDiff.title')}</SheetTitle>
          <SheetDescription>
            {t('schemaDiff.description', {
              branch,
              against: diff.data?.against ?? t('schemaDiff.parent'),
            })}
          </SheetDescription>
        </SheetHeader>
        <div className="space-y-4 px-4 pb-4">
          <label className="flex items-center gap-2 text-sm">
            {t('schemaDiff.against')}
            <NativeSelect
              value={against}
              onChange={(e) => {
                setAgainst(e.target.value)
              }}
            >
              <option value="">{t('schemaDiff.parent')}</option>
              {options.map((b) => (
                <option key={b.name} value={b.name}>
                  {b.name}
                </option>
              ))}
            </NativeSelect>
          </label>
          {diff.isLoading ? (
            <Skeleton className="h-32 w-full" />
          ) : notReady ? (
            <Alert>
              <AlertDescription>{t('notReady')}</AlertDescription>
            </Alert>
          ) : diff.error ? (
            <Alert variant="destructive">
              <AlertDescription>
                {t('schemaDiff.loadFailed', { error: diff.error.message })}
              </AlertDescription>
            </Alert>
          ) : diff.data ? (
            <SchemaDiffResult result={diff.data} />
          ) : null}
        </div>
      </SheetContent>
    </Sheet>
  )
}
