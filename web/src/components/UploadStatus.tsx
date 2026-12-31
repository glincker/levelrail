import { Progress } from '@/components/ui/progress'

/** A percent bar while bytes are sent, then the processing text. */
export function UploadStatus({
  percent,
  sending,
  processing,
}: {
  percent: number
  sending: string
  processing: string
}) {
  if (percent >= 100) {
    return (
      <p role="status" className="text-xs text-muted-foreground">
        {processing}
      </p>
    )
  }
  return (
    <div className="space-y-1">
      <p className="text-xs text-muted-foreground">{sending}</p>
      <Progress value={percent} aria-label={sending} />
    </div>
  )
}
