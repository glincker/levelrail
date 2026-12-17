import { useQuery } from '@tanstack/react-query'
import { useIsRoot } from '@/hooks/useIsRoot'
import { devModeQueryOptions } from '../../queries/devMode'

const MCP_FEATURE = 'mcp-http'

/** True when the viewer is root and mcp-http is on, so a host section can hide itself. */
export function useConnectedClientsEnabled(): boolean {
  const isRoot = useIsRoot()
  const { data: dev } = useQuery(devModeQueryOptions())
  return isRoot && !!dev?.experimental.includes(MCP_FEATURE)
}

// ref: ca3eb6b70c80
