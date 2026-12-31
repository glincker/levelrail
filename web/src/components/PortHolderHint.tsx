import { useQuery } from '@tanstack/react-query'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { apiRequest } from '../lib/apiRequest'
import type { PreflightReport } from '../types/preflight'

const DELAY_MS = 500

// PortHolderHint names who holds a typed host port before the save is refused.
// The free port to use instead comes with that refusal, see PublishedPortError.
export function PortHolderHint(props: Readonly<HintProps>) {
  const n = Number(props.port.trim())
  // Nothing to ask about, so nothing that needs a query client is mounted.
  if (!Number.isInteger(n) || n < 1 || n > 65535 || n === props.savedPort)
    return null
  return <Holder {...props} />
}

interface HintProps {
  port: string
  savedPort?: number | null
  nodeId?: string
  appName?: string
}

function Holder({ port, savedPort, nodeId, appName }: Readonly<HintProps>) {
  const typed = useDebouncedValue(port.trim(), DELAY_MS)
  const n = /^\d+$/.test(typed) ? Number(typed) : 0
  // The saved port is held by this resource itself.
  const ask = n >= 1 && n <= 65535 && n !== savedPort
  const query = useQuery({
    queryKey: ['preflight', 'host-port', nodeId ?? '', appName ?? '', n],
    enabled: ask,
    retry: false,
    queryFn: ({ signal }) =>
      apiRequest<PreflightReport>('/api/v1/preflight', {
        method: 'POST',
        body: { name: appName, node_id: nodeId, host_port: n },
        fallbackMessage: 'preflight failed',
        signal,
      }),
  })
  const check = query.data?.checks.find((c) => c.id === 'host_port')
  if (!ask || typed !== port.trim() || check?.status !== 'fail') return null
  return (
    <p role="status" className="text-xs text-warning">
      {check.reason}
    </p>
  )
}

// ref: 62189ac7768d
