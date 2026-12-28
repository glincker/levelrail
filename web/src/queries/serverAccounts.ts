import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

// Matches internal/api's serverAccountsResource.
export interface ServerKey {
  fingerprint: string
  type: string
  comment?: string
  first_seen?: string
}

export interface ServerAccount {
  name: string
  uid: number
  admin: boolean
  first_seen?: string
  keys: ServerKey[]
}

export interface AccountUndo {
  id: string
  username: string
  kind: 'key' | 'lock'
  deadline: string
}

export interface ServerAccountList {
  supported: boolean
  accounts: ServerAccount[]
  pending: AccountUndo[]
}

export interface AccountAction {
  action: 'remove_key' | 'lock' | 'confirm' | 'revert'
  username?: string
  fingerprint?: string
  undo_id?: string
}

const path = (nodeId: string) =>
  `/api/v1/nodes/${encodeURIComponent(nodeId)}/accounts`

export function useServerAccounts(nodeId: string) {
  return useQuery({
    queryKey: ['server-accounts', nodeId],
    queryFn: ({ signal }) =>
      apiRequest<ServerAccountList>(path(nodeId), {
        signal,
        fallbackMessage: 'fetch server logins failed',
      }),
    // A pending revert changes by itself.
    refetchInterval: (query) =>
      query.state.data?.pending.length ? 10_000 : false,
    retry: false,
  })
}

export function useAccountAction(nodeId: string) {
  return useApiMutation({
    fn: (body: AccountAction) =>
      apiRequest<ServerAccountList>(`${path(nodeId)}/actions`, {
        method: 'POST',
        body,
        fallbackMessage: 'change server login failed',
      }),
    invalidate: [['server-accounts', nodeId]],
  })
}

// ref: d3c9428752b3
