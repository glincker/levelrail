import { createFileRoute } from '@tanstack/react-router'
import { nodePagesQueryOptions } from '../../queries/nodes'
import {
  NodeListPage,
  NodeListPending,
} from '../../components/nodes/NodesListPage'

type NodesSearch = {
  builds?: 1
  add?: 1
  focus?: string
  return?: string
}

const flag = (v: unknown) => v === 1 || v === '1'

// The loader primes the cache; the table virtualizes itself past 50 rows.
export const Route = createFileRoute('/nodes/')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureInfiniteQueryData(nodePagesQueryOptions()),
  validateSearch: (search: Record<string, unknown>): NodesSearch => ({
    ...(flag(search.builds) ? { builds: 1 as const } : {}),
    ...(flag(search.add) ? { add: 1 as const } : {}),
    ...(typeof search.focus === 'string' && search.focus !== ''
      ? { focus: search.focus }
      : {}),
    ...(typeof search.return === 'string' && search.return !== ''
      ? { return: search.return }
      : {}),
  }),
  component: NodeListPage,
  pendingComponent: NodeListPending,
})
