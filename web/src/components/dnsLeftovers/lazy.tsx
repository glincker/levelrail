import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

const Panel = lazy(() =>
  import('./LeftoverPanel').then((m) => ({ default: m.LeftoverPanel })),
)

const Destroyed = lazy(() =>
  import('./DestroyedRecords').then((m) => ({ default: m.DestroyedRecords })),
)

/** LazyDestroyedRecords reads every zone only after a click. */
export function LazyDestroyedRecords({ zones }: { zones: string[] }) {
  const { t } = useTranslation('dnsLeftovers')
  const [open, setOpen] = useState(false)
  if (!open) {
    return (
      <Button
        size="sm"
        variant="outline"
        className="self-start"
        onClick={() => setOpen(true)}
      >
        {t('destroyed.find')}
      </Button>
    )
  }
  return (
    <Suspense fallback={null}>
      <Destroyed zones={zones} />
    </Suspense>
  )
}

/** LazyLeftovers reads the zone and every domain source only after a click. */
export function LazyLeftovers({ zone }: { zone: string }) {
  const { t } = useTranslation('dnsLeftovers')
  const [open, setOpen] = useState(false)
  if (!open) {
    return (
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        {t('find')}
      </Button>
    )
  }
  return (
    <Suspense fallback={null}>
      <Panel zone={zone} />
    </Suspense>
  )
}

// ref: 3a1f5e368bdd
