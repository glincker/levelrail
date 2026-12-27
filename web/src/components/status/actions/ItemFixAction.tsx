import { useQuery } from '@tanstack/react-query'
import { attentionFeedQueryOptions } from '@/queries/attentionFeed'
import type { AttentionItem } from '@/lib/attention'
import { FreeSpaceAction } from './FreeSpaceAction'
import { FIX_ACTIONS } from './registry'
import { RenewCertAction } from './RenewCertAction'
import { RenewNodeCertAction } from './RenewNodeCertAction'
import { UpdateAgentAction } from './UpdateAgentAction'
import { WakeNodeAction } from './WakeNodeAction'

/** The fix button for one Status row, beside the link to its page. */
export function ItemFixAction({ item }: { item: AttentionItem }) {
  // These rows are built in the browser, so they have no feed kind.
  const own = browserRowAction(item)
  if (own) return own
  return item.kind && FIX_ACTIONS[item.kind] ? <Fix item={item} /> : null
}

function browserRowAction({ id, target }: AttentionItem) {
  if (id === 'disk') return <FreeSpaceAction />
  if (target.kind === 'node') {
    if (id.startsWith('node-agent:')) {
      return <UpdateAgentAction nodeId={target.id} />
    }
    if (id.startsWith('node-cert:')) {
      return <RenewNodeCertAction nodeId={target.id} />
    }
    if (id.startsWith('node:')) return <WakeNodeAction nodeId={target.id} />
  }
  if (target.kind === 'domain' && target.name && id.startsWith('cert:')) {
    return <RenewCertAction domain={target.name} />
  }
  return null
}

function Fix({ item }: { item: AttentionItem }) {
  // Attention items drop the feed's params, so they are read from the feed.
  const feed = useQuery({
    ...attentionFeedQueryOptions(),
    retry: false,
  }).data?.find((f) => f.id === item.id)
  const Action = FIX_ACTIONS[item.kind ?? '']
  return Action && feed ? <Action item={item} feed={feed} /> : null
}

// ref: 80b1fbbe6c1a
