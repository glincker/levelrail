import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { GitCompareGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

const SchemaCompareDrawer = lazy(() =>
  import('./SchemaCompareDrawer').then((m) => ({
    default: m.SchemaCompareDrawer,
  })),
)

/** SchemaCompareButton opens the comparison, prefilled when the caller knows both databases. */
export function SchemaCompareButton({
  database,
  other,
  label,
}: Readonly<{ database?: string; other?: string; label?: string }>) {
  const { t } = useTranslation('schemaCompare')
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <GitCompareGlassIcon className="size-5" aria-hidden="true" />
        {label ?? t('open')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <SchemaCompareDrawer
            initialDatabase={database}
            initialWith={other}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}
