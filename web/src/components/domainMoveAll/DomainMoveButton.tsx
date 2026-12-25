import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

const DomainMoveDialog = lazy(() => import('./DomainMoveDialog'))

export function DomainMoveButton({
  from = '',
  to = '',
}: {
  from?: string
  to?: string
}) {
  const { t } = useTranslation('domainMoveAll')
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
        {t('open')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <DomainMoveDialog
            from={from}
            to={to}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 0e9943b99331
