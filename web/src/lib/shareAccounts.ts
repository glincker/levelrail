// One new password for the CIFS shares of one account, one share at a time.
// The password is only ever an argument and a request body: never cached, logged or put in a message.

import type { AppShareMount } from '../queries/appShares'
import { fetchApps } from '../queries/apps'
import {
  fetchNetworkShares,
  testNetworkShare,
  updateNetworkShare,
} from '../queries/networkShares'
import type { NetworkShare } from '../types/networkShare'
import { ApiError } from './apiError'
import { apiRequest } from './apiRequest'

export interface ShareAccount {
  key: string
  host: string
  username: string
  /** Mount options that change where, how or as whom the share signs in. */
  options: string
  shares: NetworkShare[]
}

// Mount options follow addr= and username= on the mount, so these override the host or the user.
const SERVER_OPTIONS = ['ip', 'addr', 'port', 'sec', 'unc', 'source']
const USER_OPTIONS = ['user', 'username', 'domain', 'dom', 'workgroup']

const pickOptions = (share: NetworkShare, names: string[]) =>
  (share.mount_options ?? '')
    .split(',')
    .map((part) => {
      const [name = '', ...value] = part.split('=')
      return [name.trim().toLowerCase(), value.join('=').trim()] as const
    })
    .filter(([name]) => names.includes(name))
    .map(([name, value]) => (value ? `${name}=${value}` : name))
    .join(',')

export const signInOptions = (share: NetworkShare) =>
  pickOptions(share, [...SERVER_OPTIONS, ...USER_OPTIONS])

const userKey = (share: NetworkShare) =>
  `${share.username ?? ''}\n${pickOptions(share, USER_OPTIONS)}`

export const sameUser = (a: NetworkShare, b: NetworkShare) =>
  userKey(a) === userKey(b)

// Host names ignore case. An address and a name stay two accounts: nothing says they are one NAS.
export const accountKey = (share: NetworkShare) =>
  `${share.host.toLowerCase()}\n${share.username ?? ''}\n${signInOptions(share)}`

export function shareAccounts(shares: NetworkShare[]): ShareAccount[] {
  const accounts = new Map<string, ShareAccount>()
  for (const share of shares) {
    if (share.protocol !== 'cifs') continue
    const key = accountKey(share)
    const account = accounts.get(key) ?? {
      key,
      host: share.host,
      username: share.username ?? '',
      options: signInOptions(share),
      shares: [],
    }
    account.shares.push(share)
    accounts.set(key, account)
  }
  return [...accounts.values()].sort(
    (a, b) => b.shares.length - a.shares.length,
  )
}

export type ReadBack = 'same' | 'edited' | 'gone' | 'failed'

export interface ShareResult {
  state: 'running' | 'changed' | 'refused' | 'unclear' | 'skipped'
  /** Why nothing was sent. */
  skipped?: 'edited' | 'gone' | 'unread'
  /** The server's own text. */
  message?: string
  readBack?: ReadBack
}

export type StopReason =
  | 'test_failed'
  | 'test_unclear'
  | 'port_only'
  | 'save_failed'
  | 'not_configured'
  | 'signed_out'
  | 'denied'
  | 'rate_limited'
  | 'stopped'

export interface RunEnd {
  stop?: StopReason
  /** The share whose test or save ended the run. */
  name?: string
  message?: string
  /** The share that passed the test with the new password. */
  tested?: string
  remaining: NetworkShare[]
}

export interface RunOptions {
  /** Test the first saved share and go on only when the mount passed. */
  verify: boolean
  onResult: (id: string, result: ShareResult) => void
  alive: () => boolean
}

const FIELDS = [
  'name',
  'protocol',
  'host',
  'remote_path',
  'mount_options',
  'username',
] as const

const sameShare = (a: NetworkShare, b: NetworkShare) =>
  FIELDS.every((f) => (a[f] ?? '') === (b[f] ?? ''))

const statusOf = (err: unknown) => (err instanceof ApiError ? err.status : 0)

function haltFor(err: unknown): StopReason | undefined {
  const status = statusOf(err)
  if (status === 401) return 'signed_out'
  if (status === 403) return 'denied'
  return status === 429 ? 'rate_limited' : undefined
}

// A message that repeats the password is dropped rather than shown.
function safeText(err: unknown, password: string): string | undefined {
  const text = err instanceof Error ? err.message : ''
  return text && !text.includes(password) ? text : undefined
}

async function readShare(id: string): Promise<NetworkShare | undefined> {
  return (await fetchNetworkShares()).find((s) => s.id === id)
}

async function readAgain(shown: NetworkShare): Promise<ReadBack> {
  try {
    const now = await readShare(shown.id)
    if (!now) return 'gone'
    return sameShare(shown, now) ? 'same' : 'edited'
  } catch {
    return 'failed'
  }
}

interface SaveEnd {
  result: ShareResult
  halt?: StopReason
}

async function saveOne(
  shown: NetworkShare,
  password: string,
  alive: () => boolean,
): Promise<SaveEnd | undefined> {
  let now: NetworkShare | undefined
  try {
    now = await readShare(shown.id)
  } catch (err) {
    return {
      result: {
        state: 'skipped',
        skipped: 'unread',
        message: safeText(err, password),
      },
      halt: haltFor(err),
    }
  }
  if (!now) return { result: { state: 'skipped', skipped: 'gone' } }
  if (!sameShare(shown, now)) {
    return { result: { state: 'skipped', skipped: 'edited' } }
  }
  if (!alive()) return undefined
  try {
    await updateNetworkShare(now.id, {
      name: now.name,
      protocol: now.protocol,
      host: now.host,
      remote_path: now.remote_path,
      mount_options: now.mount_options,
      username: now.username,
      password,
    })
    return { result: { state: 'changed' } }
  } catch (err) {
    const status = statusOf(err)
    const message = safeText(err, password)
    if (status === 501) {
      return {
        result: { state: 'refused', message },
        halt: 'not_configured',
      }
    }
    if (status >= 400 && status < 500 && status !== 408) {
      return { result: { state: 'refused', message }, halt: haltFor(err) }
    }
    return {
      result: {
        state: 'unclear',
        message,
        readBack: await readAgain(shown),
      },
    }
  }
}

export async function changeSharePasswords(
  shares: NetworkShare[],
  password: string,
  { verify, onResult, alive }: RunOptions,
): Promise<RunEnd> {
  let unproven = verify
  let tested: string | undefined
  for (const [index, share] of shares.entries()) {
    const remaining = shares.slice(index + 1)
    if (!alive()) return { stop: 'stopped', remaining: shares.slice(index) }
    onResult(share.id, { state: 'running' })
    const saved = await saveOne(share, password, alive)
    if (!saved) return { stop: 'stopped', remaining: shares.slice(index) }
    onResult(share.id, saved.result)
    const end = { name: share.name, remaining, tested }
    if (saved.halt) return { ...end, stop: saved.halt }
    if (!unproven) continue
    // Nothing was sent for a skipped share, so the next one can be the first.
    if (saved.result.state === 'skipped') continue
    if (saved.result.state !== 'changed') {
      return { ...end, stop: 'save_failed' }
    }
    if (!alive()) return { ...end, stop: 'stopped' }
    try {
      const { mounted } = await testNetworkShare(share.id)
      if (!mounted) return { ...end, stop: 'port_only' }
    } catch (err) {
      const stop =
        haltFor(err) ?? (statusOf(err) === 502 ? 'test_failed' : 'test_unclear')
      return { ...end, stop, message: safeText(err, password) }
    }
    unproven = false
    tested = share.name
  }
  return { tested, remaining: [] }
}

export interface ShareUse {
  app: string
  shares: string[]
}

export interface ShareUses {
  uses: ShareUse[]
  unchecked: string[]
  error?: string
}

/** Which of the caller's apps mount these shares. An app that could not be read is listed, never assumed free. */
export async function findShareApps(
  ids: string[],
  alive: () => boolean,
): Promise<ShareUses> {
  const found: ShareUses = { uses: [], unchecked: [] }
  let apps: string[]
  try {
    apps = (await fetchApps()).map((a) => a.name)
  } catch (err) {
    return { ...found, error: err instanceof Error ? err.message : '' }
  }
  for (const [index, app] of apps.entries()) {
    if (!alive()) break
    try {
      const { mounts } = await apiRequest<{ mounts: AppShareMount[] | null }>(
        `/api/v1/apps/${encodeURIComponent(app)}/shares`,
        { fallbackMessage: 'fetch app network shares failed' },
      )
      const used = (mounts ?? []).filter((m) => ids.includes(m.share_id))
      if (used.length > 0) {
        found.uses.push({
          app,
          shares: [...new Set(used.map((m) => m.share))],
        })
      }
    } catch (err) {
      // 403 is one app the caller may not read; 401 and 429 would fail every other one too.
      if (statusOf(err) === 401 || statusOf(err) === 429) {
        found.unchecked.push(...apps.slice(index))
        break
      }
      found.unchecked.push(app)
    }
  }
  return found
}

// ref: e96da5ebbc1c
