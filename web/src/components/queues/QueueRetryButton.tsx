import { lazy, Suspense, useState } from 'react'
import { Button } from '@/components/ui/button'
import { useIsRoot } from '../../hooks/useIsRoot'
import type { QueueRetryTarget } from '../../queries/queueRetry'

const QueueRetryDialog = lazy(() =>
  import('./QueueRetryDialog').then((m) => ({ default: m.QueueRetryDialog })),
)

// Retrying runs code in the app, so it takes root like a one-off command.
export function QueueRetryButton({
  target,
  label,
  name,
}: Readonly<{ target: QueueRetryTarget; label: string; name: string }>) {
  const isRoot = useIsRoot()
  const [open, setOpen] = useState(false)
  if (!isRoot) return null
  return (
    <>
      <Button
        type="button"
        size="xs"
        variant="outline"
        aria-label={name}
        onClick={() => {
          setOpen(true)
        }}
      >
        {label}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <QueueRetryDialog
            target={target}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: f1f0d3dbef43
