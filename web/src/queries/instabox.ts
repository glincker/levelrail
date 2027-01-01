import {
  queryOptions,
  skipToken,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { ApiError } from '@/lib/apiError'
import { apiRequest } from '@/lib/apiRequest'
import { useApiMutation } from './useApiMutation'

const BASE = '/api/v1/sandbox/accounts'

export interface InstaboxAccount {
  id: string
  name: string
  provider: 'instabox'
  login: string
  created_at: string
}

export interface InstaboxBox {
  id: string
  name: string
  state: string
  created_at: string
  delete_at: string
  managed: boolean
}

export interface InstaboxBoxList {
  boxes: InstaboxBox[]
  limit: number
  snapshot_prompt_secs?: number
}

/** A saved copy of a box's disks. */
export interface InstaboxSnapshot {
  id: string
  name: string
  status: string
  source_box_id: string
  created_at: string
  root_size_bytes: number
  data_size_bytes: number
}

export interface InstaboxExecResult {
  stdout: string
  stderr: string
  exit_code: number
  timed_out: boolean
  truncated: boolean
}

/** A machine image a new box can start from. `reason` says why it cannot. */
export interface InstaboxTemplate {
  id: string
  template_id: string
  version: string
  description: string
  os: string
  default: boolean
  latest: boolean
  available: boolean
  reason: string
}

export interface InstaboxOperation {
  type: string
  state: string
  trigger: string
  error_code: string
  created_at: string
}

export interface InstaboxLogs {
  state: string
  console: string
  console_truncated: boolean
  console_unavailable: string
  operations: InstaboxOperation[]
}

/** Plan and usage of an account. A zero means InstaBox did not say. */
export interface InstaboxPlan {
  tier: string
  card_required: boolean
  billing_url: string
  max_boxes: number
  max_box_vcpus: number
  max_box_mem_mib: number
  max_box_disk_gib: number
  boxes_in_use: number
  cost_usd: number
  credits_usd: number
  remaining_usd: number
  period_end: string
  starts_included: number
  starts_used: number
}

const amount = (value: number | null | undefined) =>
  typeof value === 'number' && Number.isFinite(value) ? value : 0

/** Fills in what a reply leaves out, so no view meets a missing number. */
const toPlan = (raw: Partial<InstaboxPlan>): InstaboxPlan => ({
  tier: raw.tier ?? '',
  card_required: raw.card_required === true,
  billing_url: raw.billing_url ?? '',
  max_boxes: amount(raw.max_boxes),
  max_box_vcpus: amount(raw.max_box_vcpus),
  max_box_mem_mib: amount(raw.max_box_mem_mib),
  max_box_disk_gib: amount(raw.max_box_disk_gib),
  boxes_in_use: amount(raw.boxes_in_use),
  cost_usd: amount(raw.cost_usd),
  credits_usd: amount(raw.credits_usd),
  remaining_usd: amount(raw.remaining_usd),
  period_end: raw.period_end ?? '',
  starts_included: amount(raw.starts_included),
  starts_used: amount(raw.starts_used),
})

export type PortAccess = 'private' | 'public'

export interface InstaboxPort {
  url: string
  access: PortAccess
  token_url: string
}

/** What the page remembers about an opened port. The token link is left out. */
export interface OpenedPort {
  port: number
  url: string
  access: PortAccess
}

const accountPath = (account: string) =>
  `${BASE}/${encodeURIComponent(account)}`
const boxPath = (account: string, box: string) =>
  `${accountPath(account)}/boxes/${encodeURIComponent(box)}`

/** The server acts on a box or snapshot made elsewhere only when its id is repeated. */
const confirmed = (box: string, confirm: boolean) =>
  confirm ? `confirm=${encodeURIComponent(box)}` : ''

const keys = {
  accounts: ['instabox', 'accounts'] as const,
  boxes: (account: string) => ['instabox', 'boxes', account] as const,
  plan: (account: string) => ['instabox', 'plan', account] as const,
  ports: (account: string, box: string) =>
    ['instabox', 'ports', account, box] as const,
  templates: (account: string) => ['instabox', 'templates', account] as const,
  snapshots: (account: string) => ['instabox', 'snapshots', account] as const,
  logs: (account: string, box: string) =>
    ['instabox', 'logs', account, box] as const,
}

const ACCOUNTS_STALE_MS = 60_000
const BOXES_STALE_MS = 15_000
const BOX_POLL_MS = 3_000
const PLAN_STALE_MS = 60_000
const TEMPLATES_STALE_MS = 5 * 60_000
const LOG_TAIL_LINES = 200
const CHANGING_STATES = new Set([
  'creating',
  'queued',
  'provisioning',
  'starting',
  'stopping',
  'pausing',
  'resuming',
  'deleting',
])

export const isChangingState = (state: string) => CHANGING_STATES.has(state)

export const CARD_URL = 'https://dashboard.instabox.sh/card'

export const needsCard = (error: Error | null | undefined) =>
  error instanceof ApiError && error.code === 'card_required'

export const instaboxAccountsOptions = () =>
  queryOptions({
    queryKey: keys.accounts,
    staleTime: ACCOUNTS_STALE_MS,
    queryFn: async ({ signal }) =>
      (
        await apiRequest<{ accounts: InstaboxAccount[] }>(BASE, {
          signal,
          fallbackMessage: 'failed to load InstaBox accounts',
        })
      ).accounts,
  })

export const useInstaboxAccounts = () => useQuery(instaboxAccountsOptions())

export function useInstaboxBoxes(account: string) {
  return useQuery({
    queryKey: keys.boxes(account),
    enabled: account !== '',
    staleTime: BOXES_STALE_MS,
    queryFn: ({ signal }) =>
      apiRequest<InstaboxBoxList>(`${accountPath(account)}/boxes`, {
        signal,
        fallbackMessage: 'failed to load boxes',
      }),
    // Poll only while a box is changing; react-query pauses it in hidden tabs.
    refetchInterval: (query) =>
      query.state.data?.boxes.some((b) => isChangingState(b.state))
        ? BOX_POLL_MS
        : false,
  })
}

// The server's limit counts only live boxes that Levelrail made.
export const boxesTowardLimit = (boxes: InstaboxBox[]) =>
  boxes.filter(
    (b) => b.managed && b.state !== 'deleted' && b.state !== 'deleting',
  ).length

const planFull = (plan: InstaboxPlan | undefined) =>
  plan !== undefined &&
  plan.max_boxes > 0 &&
  plan.boxes_in_use >= plan.max_boxes

export function useInstaboxPlan(account: string) {
  return useQuery({
    queryKey: keys.plan(account),
    enabled: account !== '',
    staleTime: PLAN_STALE_MS,
    queryFn: async ({ signal }) =>
      toPlan(
        await apiRequest<Partial<InstaboxPlan>>(
          `${accountPath(account)}/plan`,
          { signal, fallbackMessage: 'failed to load the InstaBox plan' },
        ),
      ),
    // A full account frees up by itself when a timer ends.
    refetchInterval: (query) =>
      planFull(query.state.data) ? PLAN_STALE_MS : false,
    // Coming back from adding a card must unblock the page at once.
    refetchOnWindowFocus: (query) =>
      query.state.data?.card_required ? 'always' : true,
  })
}

export interface BoxCapacity {
  used: number
  limit: number
  full: boolean
}

/** The tighter of the plan's limit and the server's own; null until known. */
export function boxCapacity(
  plan: InstaboxPlan | undefined,
  list: InstaboxBoxList | undefined,
): BoxCapacity | null {
  const limits: { used: number; limit: number }[] = []
  if (plan && plan.max_boxes > 0) {
    limits.push({ used: plan.boxes_in_use, limit: plan.max_boxes })
  }
  if (list)
    limits.push({ used: boxesTowardLimit(list.boxes), limit: list.limit })
  const tight = limits.sort((a, b) => a.limit - a.used - (b.limit - b.used))[0]
  return tight ? { ...tight, full: tight.used >= tight.limit } : null
}

export function useConnectInstabox() {
  return useApiMutation({
    fn: (vars: { name: string; api_key: string }) =>
      apiRequest<InstaboxAccount>(BASE, {
        method: 'POST',
        body: {
          name: vars.name,
          provider: 'instabox',
          api_key: vars.api_key,
        },
        fallbackMessage: 'failed to connect InstaBox',
      }),
    invalidate: [keys.accounts],
    // The key must not linger in the mutation cache.
    gcTime: 0,
    meta: { errorToast: false },
  })
}

export function useDisconnectInstabox() {
  return useApiMutation({
    fn: (account: string) =>
      apiRequest<null>(accountPath(account), {
        method: 'DELETE',
        fallbackMessage: 'failed to disconnect InstaBox',
      }),
    invalidate: [keys.accounts],
    meta: { errorToast: false },
  })
}

export function useCreateBox(account: string) {
  return useApiMutation({
    fn: ({
      confirm = false,
      ...body
    }: {
      name: string
      ttl_seconds: number
      template_id?: string
      snapshot_id?: string
      confirm?: boolean
    }) => {
      const query = confirmed(body.snapshot_id ?? '', confirm)
      return apiRequest<InstaboxBox>(
        `${accountPath(account)}/boxes${query && `?${query}`}`,
        { method: 'POST', body, fallbackMessage: 'failed to create box' },
      )
    },
    invalidate: [keys.boxes(account), keys.plan(account)],
    meta: { errorToast: false },
  })
}

/** What the account's plan can start, and what it cannot with the reason. */
export function useInstaboxTemplates(account: string) {
  return useQuery({
    queryKey: keys.templates(account),
    staleTime: TEMPLATES_STALE_MS,
    queryFn: async ({ signal }) =>
      (
        await apiRequest<{ templates?: InstaboxTemplate[] | null }>(
          `${accountPath(account)}/templates`,
          { signal, fallbackMessage: 'failed to load templates' },
        )
      ).templates ?? [],
  })
}

export function useBoxPower(account: string, box: string) {
  return useApiMutation({
    fn: (vars: { action: 'pause' | 'resume'; confirm: boolean }) => {
      const query = confirmed(box, vars.confirm)
      return apiRequest<InstaboxBox>(
        `${boxPath(account, box)}/${vars.action}${query && `?${query}`}`,
        { method: 'POST', fallbackMessage: `failed to ${vars.action} the box` },
      )
    },
    invalidate: [keys.boxes(account), keys.plan(account)],
    meta: { errorToast: false },
  })
}

export function useForkBox(account: string, box: string) {
  return useApiMutation({
    fn: ({
      confirm,
      ...body
    }: {
      name: string
      ttl_seconds: number
      confirm: boolean
    }) => {
      const query = confirmed(box, confirm)
      return apiRequest<InstaboxBox>(
        `${boxPath(account, box)}/fork${query && `?${query}`}`,
        { method: 'POST', body, fallbackMessage: 'failed to fork the box' },
      )
    },
    invalidate: [keys.boxes(account), keys.plan(account)],
    meta: { errorToast: false },
  })
}

export function useSaveSnapshot(account: string, box: string) {
  return useApiMutation({
    fn: ({ confirm, name }: { name: string; confirm: boolean }) => {
      const query = confirmed(box, confirm)
      return apiRequest<InstaboxSnapshot>(
        `${boxPath(account, box)}/snapshots${query && `?${query}`}`,
        {
          method: 'POST',
          body: { name },
          fallbackMessage: 'failed to save the snapshot',
        },
      )
    },
    invalidate: [keys.snapshots(account)],
    meta: { errorToast: false },
  })
}

export function useInstaboxSnapshots(account: string) {
  return useQuery({
    queryKey: keys.snapshots(account),
    staleTime: BOXES_STALE_MS,
    queryFn: async ({ signal }) =>
      (
        await apiRequest<{ snapshots?: InstaboxSnapshot[] | null }>(
          `${accountPath(account)}/snapshots`,
          { signal, fallbackMessage: 'failed to load snapshots' },
        )
      ).snapshots ?? [],
    // A running box answers with a pending snapshot that finishes later.
    refetchInterval: (query) =>
      query.state.data?.some((s) => s.status === 'pending')
        ? BOX_POLL_MS
        : false,
  })
}

export function useDeleteSnapshot(account: string) {
  return useApiMutation({
    fn: (snapshot: string) =>
      apiRequest<null>(
        `${accountPath(account)}/snapshots/${encodeURIComponent(snapshot)}?confirm=${encodeURIComponent(snapshot)}`,
        { method: 'DELETE', fallbackMessage: 'failed to delete the snapshot' },
      ),
    invalidate: [keys.snapshots(account)],
    meta: { errorToast: false },
  })
}

export function useBoxLogs(account: string, box: string, confirm: boolean) {
  return useQuery({
    queryKey: [...keys.logs(account, box), confirm],
    queryFn: ({ signal }) => {
      const query = confirmed(box, confirm)
      return apiRequest<InstaboxLogs>(
        `${boxPath(account, box)}/logs?tail=${String(LOG_TAIL_LINES)}${query && `&${query}`}`,
        { signal, fallbackMessage: 'failed to load the box logs' },
      )
    },
    staleTime: 0,
    // The console may show credentials, so drop it when the dialog closes.
    gcTime: 0,
  })
}

export function useDeleteBox(account: string) {
  return useApiMutation({
    fn: (box: string) =>
      apiRequest<null>(
        `${boxPath(account, box)}?confirm=${encodeURIComponent(box)}`,
        { method: 'DELETE', fallbackMessage: 'failed to delete box' },
      ),
    invalidate: [keys.boxes(account), keys.plan(account)],
    meta: { errorToast: false },
  })
}

export function useBoxExec(account: string) {
  return useApiMutation({
    fn: ({
      box,
      ...body
    }: {
      box: string
      command: string
      timeout_seconds: number
    }) =>
      apiRequest<InstaboxExecResult>(`${boxPath(account, box)}/exec`, {
        method: 'POST',
        body,
        fallbackMessage: 'failed to run the command',
      }),
    invalidate: [],
    meta: { errorToast: false },
  })
}

// InstaBox has no list of open ports, so show the ones opened in this tab.
export function useOpenedPorts(account: string, box: string) {
  return useQuery<OpenedPort[]>({
    queryKey: keys.ports(account, box),
    queryFn: skipToken,
    initialData: [],
    staleTime: Infinity,
    gcTime: Infinity,
  }).data
}

export function useOpenPort(account: string, box: string) {
  const queryClient = useQueryClient()
  return useApiMutation({
    fn: (vars: { port: number; access: PortAccess }) =>
      apiRequest<InstaboxPort>(`${boxPath(account, box)}/ports`, {
        method: 'POST',
        body: vars,
        fallbackMessage: 'failed to open the port',
      }),
    // The token link is a credential, so drop it when the dialog closes.
    gcTime: 0,
    invalidate: [],
    onSuccess: ({ url, access }, { port }) => {
      queryClient.setQueryData<OpenedPort[]>(
        keys.ports(account, box),
        (old = []) => [
          ...old.filter((p) => p.port !== port),
          { port, url, access },
        ],
      )
    },
    meta: { errorToast: false },
  })
}

export function useClosePort(account: string, box: string) {
  const queryClient = useQueryClient()
  return useApiMutation({
    fn: (port: number) =>
      apiRequest<null>(`${boxPath(account, box)}/ports/${String(port)}`, {
        method: 'DELETE',
        fallbackMessage: 'failed to close the port',
      }),
    invalidate: [],
    onSuccess: (_, port) => {
      queryClient.setQueryData<OpenedPort[]>(
        keys.ports(account, box),
        (old = []) => old.filter((p) => p.port !== port),
      )
    },
    meta: { errorToast: false },
  })
}

// ref: 4cabdec0db4a
