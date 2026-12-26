import { normalizeNodeProviders } from '../lib/nodeProviders/normalize'
import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import type {
  NodeProviderMethod,
  NodeProviderRegionResource,
  NodeProviderResource,
  NodeProviderSizeResource,
  NodeProviderTestResult,
  NodeProvisionResource,
} from '../types/nodeProvision'
import { ApiError, readErrorMessage } from '../lib/apiError'

export const nodeProviderKeys = {
  all: ['node-providers'] as const,
  list: () => [...nodeProviderKeys.all, 'list'] as const,
  regions: (provider: string) =>
    [...nodeProviderKeys.all, provider, 'regions'] as const,
  sizes: (provider: string, region: string) =>
    [...nodeProviderKeys.all, provider, 'sizes', region] as const,
}

export const nodeProvisionKeys = {
  all: ['node-provisions'] as const,
  list: () => [...nodeProvisionKeys.all, 'list'] as const,
  detail: (id: string) => [...nodeProvisionKeys.all, 'detail', id] as const,
}

async function fetchNodeProviders(): Promise<NodeProviderResource[]> {
  const res = await fetch('/api/v1/node-providers')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch node providers failed: ${res.status}`),
    )
  }
  // Catalog rows share the route and carry no provider id, so they drop out here.
  return normalizeNodeProviders(await res.json())
}

export function nodeProviderListQueryOptions() {
  return queryOptions({
    queryKey: nodeProviderKeys.list(),
    queryFn: fetchNodeProviders,
  })
}

export function useNodeProviders(enabled = true) {
  return useQuery({ ...nodeProviderListQueryOptions(), enabled })
}

// The fields after token are aws-only: hetzner/digitalocean use token
// alone as their single bearer API token, aws uses token as the access
// key id paired with secretAccessKey (or useAmbientCredentials to skip
// both and use this control plane's own AWS identity instead).
export interface SetNodeProviderCredentialInput {
  provider: string
  method?: NodeProviderMethod
  verify?: boolean
  label?: string
  location?: string
  notes?: string
  token: string
  secret_access_key?: string
  session_token?: string
  region?: string
  role_arn?: string
  use_ambient_credentials?: boolean
  // oracle api_key only; the private key is sealed server side, never returned.
  tenancy_ocid?: string
  user_ocid?: string
  fingerprint?: string
  private_key_pem?: string
  compartment_ocid?: string
  subnet_ocid?: string
}

async function setNodeProviderCredential(
  input: SetNodeProviderCredentialInput,
): Promise<NodeProviderResource> {
  const res = await fetch('/api/v1/node-providers', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `set node provider credential failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as NodeProviderResource
}

export function useSetNodeProviderCredential() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: setNodeProviderCredential,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: nodeProviderKeys.list() })
    },
  })
}

// POST /api/v1/node-providers/{provider}/test: with a body it tests the
// candidate credential and stores nothing, without one the stored one.
async function testNodeProvider(input: {
  provider: string
  candidate?: Omit<SetNodeProviderCredentialInput, 'provider'>
}): Promise<NodeProviderTestResult> {
  const res = await fetch(
    `/api/v1/node-providers/${encodeURIComponent(input.provider)}/test`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: input.candidate ? JSON.stringify(input.candidate) : undefined,
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `test node provider failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeProviderTestResult
}

export function useTestNodeProvider() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: testNodeProvider,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: nodeProviderKeys.list() })
    },
  })
}

export interface DisconnectNodeProviderInput {
  provider: string
  force?: boolean
}

async function disconnectNodeProvider({
  provider,
  force,
}: DisconnectNodeProviderInput): Promise<void> {
  const query = force ? '?force=true' : ''
  const res = await fetch(
    `/api/v1/node-providers/${encodeURIComponent(provider)}${query}`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `disconnect node provider failed: ${res.status}`,
      ),
    )
  }
}

export function useDisconnectNodeProvider() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: disconnectNodeProvider,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: nodeProviderKeys.list() })
    },
  })
}

async function fetchNodeProviderRegions(
  provider: string,
): Promise<NodeProviderRegionResource[]> {
  const res = await fetch(
    `/api/v1/node-providers/${encodeURIComponent(provider)}/regions`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch node provider regions failed: ${res.status}`,
      ),
    )
  }
  return ((await res.json()) as NodeProviderRegionResource[] | null) ?? []
}

// enabled gates the query on a provider actually being selected in the
// wizard: there's nothing to fetch before that, and every known provider
// requiring a stored credential means an unconditional fetch would just
// 400 on first render.
export function useNodeProviderRegions(provider: string, enabled: boolean) {
  return useQuery({
    queryKey: nodeProviderKeys.regions(provider),
    queryFn: () => fetchNodeProviderRegions(provider),
    enabled: enabled && provider !== '',
  })
}

async function fetchNodeProviderSizes(
  provider: string,
  region: string,
): Promise<NodeProviderSizeResource[]> {
  const params = region ? `?region=${encodeURIComponent(region)}` : ''
  const res = await fetch(
    `/api/v1/node-providers/${encodeURIComponent(provider)}/sizes${params}`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch node provider sizes failed: ${res.status}`,
      ),
    )
  }
  return ((await res.json()) as NodeProviderSizeResource[] | null) ?? []
}

export function useNodeProviderSizes(
  provider: string,
  region: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: nodeProviderKeys.sizes(provider, region),
    queryFn: () => fetchNodeProviderSizes(provider, region),
    enabled: enabled && provider !== '' && region !== '',
  })
}

export interface CreateNodeProvisionInput {
  provider: string
  region: string
  size: string
  name: string
  role: 'general' | 'build'
  control_plane_addr: string
  // aws only: opts into a dedicated security group with TCP 22 open,
  // off by default (internal/provision.CreateOpts.AllowSSHInbound).
  // Other providers ignore this field.
  allow_ssh_inbound?: boolean
  // A saved script that runs on first boot.
  bootstrap_script_id?: string
}

async function createNodeProvision(
  input: CreateNodeProvisionInput,
): Promise<NodeProvisionResource> {
  const res = await fetch('/api/v1/nodes/provision', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `create node provision failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as NodeProvisionResource
}

export function useCreateNodeProvision() {
  return useMutation({
    meta: { errorToast: false },
    mutationFn: createNodeProvision,
  })
}

async function fetchNodeProvision(id: string): Promise<NodeProvisionResource> {
  const res = await fetch(`/api/v1/node-provisions/${encodeURIComponent(id)}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch node provision failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeProvisionResource
}

// PROVISION_POLL_INTERVAL_MS is the wizard's own progress-view poll
// cadence: fast enough to feel live, without hammering the provider API
// GET /api/v1/node-provisions/{id} recomputes status against on every
// call. Polling stops once the provision reaches a terminal status.
const PROVISION_POLL_INTERVAL_MS = 3_000

// Callers watch the returned status themselves (see AddNodeWizard) and
// invalidate nodeKeys.list() once it turns "ready": refetchInterval must
// stay a pure function of query state, not a place to run side effects.
export function useNodeProvision(id: string | null) {
  return useQuery({
    queryKey: nodeProvisionKeys.detail(id ?? ''),
    queryFn: () => fetchNodeProvision(id ?? ''),
    enabled: id !== null,
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === 'ready' ||
        status === 'failed' ||
        status === 'destroying' ||
        status === 'destroyed'
        ? false
        : PROVISION_POLL_INTERVAL_MS
    },
  })
}

export async function fetchNodeProvisions(): Promise<NodeProvisionResource[]> {
  const res = await fetch('/api/v1/node-provisions')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `fetch node provisions failed: ${res.status}`,
      ),
    )
  }
  return ((await res.json()) as NodeProvisionResource[] | null) ?? []
}

// Servers on their way in or out, and those whose create or delete failed.
export function needsLifecycleAttention(p: NodeProvisionResource): boolean {
  const state = p.lifecycle?.state
  return (
    state === 'creating' ||
    state === 'enrolling' ||
    state === 'deleting' ||
    state === 'delete_failed' ||
    state === 'failed'
  )
}

// Poll only while a server is on its way in or out, so its badge settles.
export function useNodeProvisions(enabled = true) {
  return useQuery({
    queryKey: nodeProvisionKeys.list(),
    queryFn: fetchNodeProvisions,
    enabled,
    refetchInterval: (query) =>
      query.state.data?.some(
        (p) =>
          p.status === 'destroying' ||
          p.lifecycle?.state === 'deleting' ||
          p.lifecycle?.state === 'creating' ||
          p.lifecycle?.state === 'enrolling',
      )
        ? PROVISION_POLL_INTERVAL_MS
        : false,
  })
}

export interface DestroyNodeProvisionInput {
  id: string
  force?: boolean
}

// Force only answers this refusal. Other 409s, such as an unknown create outcome, must never offer it.
export function isWorkloadsRefusal(err: unknown): boolean {
  return (
    err instanceof ApiError &&
    err.status === 409 &&
    err.message.startsWith('the node still runs workloads')
  )
}

// DELETE is idempotent: 200 also for an already destroyed server, 202 while the
// provider still lists it.
async function destroyNodeProvision(
  input: DestroyNodeProvisionInput,
): Promise<NodeProvisionResource> {
  const query = input.force ? '?force=true' : ''
  const res = await fetch(
    `/api/v1/node-provisions/${encodeURIComponent(input.id)}${query}`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(
        res,
        `destroy node provision failed: ${res.status}`,
      ),
    )
  }
  return (await res.json()) as NodeProvisionResource
}

// Destroys only if the control plane finds the node cordoned and empty and the
// server is still serverId. It takes no force: the two cannot be combined.
export async function retireNodeProvision(
  provisionId: string,
  nodeId: string,
  serverId: string,
): Promise<NodeProvisionResource> {
  const query = new URLSearchParams({
    retire_node: nodeId,
    server_id: serverId,
  }).toString()
  const res = await fetch(
    `/api/v1/node-provisions/${encodeURIComponent(provisionId)}?${query}`,
    { method: 'DELETE' },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `retire node failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeProvisionResource
}

export function useDestroyNodeProvision() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: destroyNodeProvision,
    // A refused or failed destroy can change the row too.
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: nodeProvisionKeys.all })
      void queryClient.invalidateQueries({ queryKey: ['nodes'] })
      void queryClient.invalidateQueries({ queryKey: nodeProviderKeys.all })
    },
  })
}

export interface ConfirmNodeProvisionGoneInput {
  id: string
  forceConsoleChecked?: boolean
}

// 200 with a status other than destroyed means the server still exists.
async function confirmNodeProvisionGone(
  input: ConfirmNodeProvisionGoneInput,
): Promise<NodeProvisionResource> {
  const res = await fetch(
    `/api/v1/node-provisions/${encodeURIComponent(input.id)}/confirm-gone`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: input.forceConsoleChecked
        ? JSON.stringify({ force_console_checked: true })
        : undefined,
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `confirm gone failed: ${res.status}`),
    )
  }
  return (await res.json()) as NodeProvisionResource
}

export function useConfirmNodeProvisionGone() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: confirmNodeProvisionGone,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: nodeProvisionKeys.all })
      void queryClient.invalidateQueries({ queryKey: nodeProviderKeys.all })
    },
  })
}
