import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

const Panel = lazy(() =>
  import('./UnfinishedPanel').then((m) => ({ default: m.UnfinishedPanel })),
)

/** LazyUnfinished asks the provider only after a click, since the calls can be billed. */
export function LazyUnfinished({ bucketId }: Readonly<{ bucketId: string }>) {
  const { t } = useTranslation('bucketUnfinished')
  const [open, setOpen] = useState(false)
  if (!open) {
    return (
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => setOpen(true)}
      >
        {t('find')}
      </Button>
    )
  }
  return (
    <Suspense fallback={null}>
      <Panel bucketId={bucketId} />
    </Suspense>
  )
}

// ref: b0055d01a2dd
