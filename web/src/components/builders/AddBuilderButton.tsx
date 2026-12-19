import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

// The dialog chunk loads on first click so the nodes page stays light.
const AddBuilderDialog = lazy(() => import('./AddBuilderDialog'))

export function AddBuilderButton({
  variant = 'outline',
  open: openProp,
  onOpenChange,
}: Readonly<{
  variant?: 'outline' | 'default'
  /** Controlled open, so other entry points can open the dialog without clicking this button. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
}>) {
  const { t } = useTranslation('nodes')
  const [innerOpen, setInnerOpen] = useState(false)
  const open = openProp ?? innerOpen
  const setOpen = (next: boolean) => {
    setInnerOpen(next)
    onOpenChange?.(next)
  }
  const [loaded, setLoaded] = useState(false)
  return (
    <>
      <Button
        size="sm"
        variant={variant}
        aria-haspopup="dialog"
        onClick={() => {
          setLoaded(true)
          setOpen(true)
        }}
      >
        <PlusGlassIcon size="1.4em" />
        {t('builders.addButton')}
      </Button>
      {loaded || open ? (
        <Suspense fallback={null}>
          <AddBuilderDialog open={open} onOpenChange={setOpen} />
        </Suspense>
      ) : null}
    </>
  )
}
