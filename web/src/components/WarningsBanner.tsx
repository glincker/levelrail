import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

/** Non-blocking server warnings as a warning alert. Renders nothing when empty. */
export function WarningsBanner({
  title,
  warnings,
  className,
}: {
  title: string
  warnings?: string[]
  className?: string
}) {
  if (!warnings || warnings.length === 0) return null
  return (
    <Alert variant="warning" className={className}>
      <TriangleAlertGlassIcon aria-hidden="true" />
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>
        <ul className="list-disc space-y-1 pl-5">
          {warnings.map((w) => (
            <li key={w}>{w}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
}
