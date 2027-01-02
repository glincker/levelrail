import { lazy, Suspense, useState, type ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { CoverageRow } from '../../../types/backupCoverage'
import { hasBackup } from './restoreModel'

const RestoreFlow = lazy(() => import('./RestoreFlow'))

/** RestoreButton opens the restore flow, on one resource or asking which. */
export function RestoreButton({
  rows = [],
  row,
  variant = 'outline',
}: {
  rows?: CoverageRow[]
  row?: CoverageRow
  variant?: ComponentProps<typeof Button>['variant']
}) {
  const { t } = useTranslation('backupsToday')
  const [open, setOpen] = useState(false)
  if (!row && !rows.some(hasBackup)) return null
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant={variant}
        onClick={() => {
          setOpen(true)
        }}
      >
        <RestoreGlassIcon className="size-4" aria-hidden="true" />
        {row ? t('restore.open') : t('restore.title')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <RestoreFlow
            rows={rows}
            initial={row}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 2b888f962006
