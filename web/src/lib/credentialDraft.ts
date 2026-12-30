import {
  getStoredUsername,
  readPersistedUsername,
  subscribeStoredUsername,
} from './authStore'

// Opt-in draft keeping for the provider credential modal. Timed drafts are AES-GCM encrypted
// with a non-extractable key held in IndexedDB: this protects a casual disk read, not page script.
export type DraftChoice = 'off' | 'tab' | number

const env = import.meta.env as Record<string, unknown>

/** Timed choices in minutes, from VITE_CREDENTIAL_DRAFT_MINUTES (comma list). */
export const DRAFT_MINUTES: number[] = (() => {
  const raw =
    typeof env.VITE_CREDENTIAL_DRAFT_MINUTES === 'string'
      ? env.VITE_CREDENTIAL_DRAFT_MINUTES
      : '5,30,480'
  const list = raw
    .split(',')
    .map((s) => Number.parseInt(s.trim(), 10))
    .filter((n) => Number.isFinite(n) && n > 0)
  return list.length > 0 ? list : [5, 30, 480]
})()

const PREF_KEY = 'levelrail.credDraft.choice.v1'
const DRAFT_PREFIX = 'levelrail.credDraft.v1.'
const KEY_DB = 'levelrail-credential-draft'

export interface KeyStore {
  get(): Promise<CryptoKey | null>
  put(key: CryptoKey): Promise<void>
}

export interface DraftDeps {
  local: Storage
  session: Storage
  /** Undefined off HTTPS: timed choices then behave as tab only. */
  subtle?: SubtleCrypto
  keys: KeyStore
  now: () => number
  user: () => string | null
}

interface Stored {
  user: string
  provider: string
  mode: string
  expires: number
  choice: 'tab' | 'timed'
  fields?: Record<string, string>
  iv?: string
  ct?: string
}

export interface RestoredDraft {
  values: Record<string, string>
  expires: number
}

function b64(buf: ArrayBuffer | Uint8Array): string {
  const bytes = buf instanceof Uint8Array ? buf : new Uint8Array(buf)
  let s = ''
  bytes.forEach((b) => {
    s += String.fromCharCode(b)
  })
  return btoa(s)
}

function unb64(s: string): Uint8Array<ArrayBuffer> {
  const bin = atob(s)
  const out = new Uint8Array(new ArrayBuffer(bin.length))
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i)
  return out
}

function idbKeyStore(): KeyStore {
  const open = () =>
    new Promise<IDBDatabase>((resolve, reject) => {
      const req = indexedDB.open(KEY_DB, 1)
      req.onupgradeneeded = () => req.result.createObjectStore('k')
      req.onsuccess = () => resolve(req.result)
      req.onerror = () => reject(new Error('key store failed'))
    })
  return {
    async get() {
      const db = await open()
      return new Promise((resolve, reject) => {
        const r = db.transaction('k').objectStore('k').get('key')
        r.onsuccess = () => resolve((r.result as CryptoKey | undefined) ?? null)
        r.onerror = () => reject(new Error('key store failed'))
      })
    },
    async put(key) {
      const db = await open()
      return new Promise((resolve, reject) => {
        const tx = db.transaction('k', 'readwrite')
        tx.objectStore('k').put(key, 'key')
        tx.oncomplete = () => resolve()
        tx.onerror = () => reject(new Error('key store failed'))
      })
    },
  }
}

function defaultDeps(): DraftDeps {
  return {
    local: localStorage,
    session: sessionStorage,
    subtle: globalThis.crypto?.subtle,
    keys: idbKeyStore(),
    now: () => Date.now(),
    user: readPersistedUsername,
  }
}

export function createDraftStore(deps: DraftDeps = defaultDeps()) {
  const keyOf = (provider: string) => DRAFT_PREFIX + provider

  async function aesKey(create: boolean): Promise<CryptoKey | null> {
    const have = await deps.keys.get()
    if (have || !create || !deps.subtle) return have
    const key = await deps.subtle.generateKey(
      { name: 'AES-GCM', length: 256 },
      false,
      ['encrypt', 'decrypt'],
    )
    await deps.keys.put(key)
    return key
  }

  function remove(provider: string) {
    deps.local.removeItem(keyOf(provider))
    deps.session.removeItem(keyOf(provider))
  }

  function clearAll() {
    for (const store of [deps.local, deps.session]) {
      const doomed: string[] = []
      for (let i = 0; i < store.length; i++) {
        const k = store.key(i)
        if (k?.startsWith(DRAFT_PREFIX)) doomed.push(k)
      }
      doomed.forEach((k) => store.removeItem(k))
    }
  }

  return {
    getChoice(): DraftChoice {
      const raw = deps.local.getItem(PREF_KEY)
      if (raw === 'tab') return 'tab'
      const n = Number(raw)
      return DRAFT_MINUTES.includes(n) ? n : 'off'
    },
    // Off wipes every stored draft at once.
    setChoice(choice: DraftChoice) {
      deps.local.setItem(PREF_KEY, String(choice))
      if (choice === 'off') clearAll()
    },
    clear: remove,
    clearAll,
    /** Tab choice keeps non secret fields only; timed choices keep everything, encrypted. */
    async save(
      provider: string,
      mode: string,
      choice: DraftChoice,
      values: Record<string, string>,
      sensitive: ReadonlySet<string>,
    ) {
      if (choice === 'off') return remove(provider)
      if (Object.keys(values).length === 0) return remove(provider)
      // Drafts belong to one account; with nobody signed in there is no owner.
      const user = deps.user()
      if (!user) return remove(provider)
      // Without WebCrypto nothing can be encrypted, so secrets are never stored.
      if (choice === 'tab' || !deps.subtle) {
        deps.local.removeItem(keyOf(provider))
        const fields = Object.fromEntries(
          Object.entries(values).filter(([k]) => !sensitive.has(k)),
        )
        const rec: Stored = {
          user,
          provider,
          mode,
          choice: 'tab',
          expires: Number.MAX_SAFE_INTEGER,
          fields,
        }
        deps.session.setItem(keyOf(provider), JSON.stringify(rec))
        return
      }
      const key = await aesKey(true)
      if (!key) return
      const iv = new Uint8Array(new ArrayBuffer(12))
      crypto.getRandomValues(iv)
      const ct = await deps.subtle.encrypt(
        { name: 'AES-GCM', iv },
        key,
        new TextEncoder().encode(JSON.stringify(values)),
      )
      // Encryption is async: a sign out or account change meanwhile must not be re-written.
      if (deps.user() !== user) return
      const rec: Stored = {
        user,
        provider,
        mode,
        choice: 'timed',
        expires: deps.now() + choice * 60_000,
        iv: b64(iv),
        ct: b64(ct),
      }
      deps.local.setItem(keyOf(provider), JSON.stringify(rec))
    },
    /** Expired, other mode or other account drafts are deleted and ignored. */
    async load(provider: string, mode: string): Promise<RestoredDraft | null> {
      const raw =
        deps.local.getItem(keyOf(provider)) ??
        deps.session.getItem(keyOf(provider))
      if (!raw) return null
      let rec: Stored
      try {
        rec = JSON.parse(raw) as Stored
      } catch {
        remove(provider)
        return null
      }
      if (
        !rec.user ||
        rec.user !== deps.user() ||
        rec.provider !== provider ||
        rec.mode !== mode ||
        rec.expires <= deps.now()
      ) {
        remove(provider)
        return null
      }
      if (rec.choice === 'tab') {
        return rec.fields ? { values: rec.fields, expires: rec.expires } : null
      }
      try {
        const key = await aesKey(false)
        if (!key || !rec.iv || !rec.ct || !deps.subtle)
          throw new Error('no key')
        const plain = await deps.subtle.decrypt(
          { name: 'AES-GCM', iv: unb64(rec.iv) },
          key,
          unb64(rec.ct),
        )
        const values = JSON.parse(new TextDecoder().decode(plain)) as Record<
          string,
          string
        >
        return { values, expires: rec.expires }
      } catch {
        remove(provider)
        return null
      }
    },
  }
}

let shared: ReturnType<typeof createDraftStore> | null = null
export function draftStore() {
  shared ??= createDraftStore()
  return shared
}

// Signing out (or a 401) clears the stored username; wipe every draft with it.
let wired = false
export function wireDraftSignOutWipe() {
  if (wired) return
  wired = true
  subscribeStoredUsername(() => {
    if (!getStoredUsername()) draftStore().clearAll()
  })
}

// ref: 2c24415af8ed
