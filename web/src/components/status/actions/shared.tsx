import type { AttentionFeedItem } from '@/queries/attentionFeed'
import type { AttentionItem } from '@/lib/attention'

export interface FixActionProps {
  item: AttentionItem
  feed: AttentionFeedItem
}

/** The server's own message, as sent. */
export function ActionError({ error }: { error: Error | null | undefined }) {
  if (!error) return null
  return (
    <p role="alert" className="w-full text-xs wrap-anywhere text-destructive">
      {error.message}
    </p>
  )
}

// ref: defd65f0c651
