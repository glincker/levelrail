import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

/** The first test of a just saved destination: it is kept either way, a failure shows why. */
export function SavedConnectionTest({
  error,
  labels,
  pending,
  onRetry,
  onClose,
}: Readonly<{
  error: string | null
  labels: {
    testing: string
    failed: string
    retry: string
    close: string
  }
  pending: boolean
  onRetry: () => void
  onClose: () => void
}>) {
  return (
    <div className="space-y-3">
      {pending || error === null ? (
        <p role="status" className="text-sm text-muted-foreground">
          {labels.testing}
        </p>
      ) : (
        <Alert variant="destructive">
          <AlertTitle>{labels.failed}</AlertTitle>
          <AlertDescription className="break-words">{error}</AlertDescription>
        </Alert>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" onClick={onClose}>
          {labels.close}
        </Button>
        <Button type="button" disabled={pending} onClick={onRetry}>
          {labels.retry}
        </Button>
      </div>
    </div>
  )
}

// ref: defe048c6ad2
