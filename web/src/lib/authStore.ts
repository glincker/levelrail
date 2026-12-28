// Client-side mirror of "is there a logged-in session," framework-agnostic
// so it can be read from route beforeLoad hooks (see routes/__root.tsx and
// routes/login.tsx) and from main.tsx's imperative navigation, not just
// from React components (see hooks/useAuthUsername.ts for the React-facing
// wrapper).
//
// The real session lives in an httpOnly cookie the frontend cannot read.
// lib/authBoot.ts settles this value against the server before the first
// render, so route guards read it without a round trip per navigation; a
// later 401 clears it through the handler in main.tsx.
//
// Persisted so the next load knows to prime shell data early and can tell
// an expired session apart from a first visit.

const STORAGE_KEY = 'app-auth-username'

// Separate from STORAGE_KEY above: that key means "is there a live
// session," and clearStoredUsername (called on logout/401) wipes it.
// This one survives logout on purpose, so a returning operator's
// username is already filled in on the next visit instead of retyped.
const LAST_USERNAME_STORAGE_KEY = 'app-last-username'

import { clearUserStorage, unsubscribeBrowserPush } from './clearUserStorage'

type Listener = () => void

const listeners = new Set<Listener>()

function readFromStorage(): string | null {
  try {
    return window.localStorage.getItem(STORAGE_KEY)
  } catch {
    // localStorage can throw in private-browsing/storage-restricted
    // contexts. Falling back to "no stored session" just means the
    // beforeLoad guard sends the user to /login, which is always a safe
    // default, never a broken one.
    return null
  }
}

let cachedUsername: string | null = readFromStorage()

function writeToStorage(username: string | null): void {
  try {
    if (username === null) {
      window.localStorage.removeItem(STORAGE_KEY)
    } else {
      window.localStorage.setItem(STORAGE_KEY, username)
    }
  } catch {
    // See readFromStorage: cachedUsername still updates in memory below,
    // so auth state stays correct for the rest of this tab's lifetime,
    // it just won't survive a reload.
  }
}

function emit(): void {
  for (const listener of listeners) {
    listener()
  }
}

export function getStoredUsername(): string | null {
  return cachedUsername
}

export function setStoredUsername(username: string): void {
  // A different account on this browser must not inherit the last one's content.
  const previous = getLastUsername()
  if (previous && previous !== username) {
    clearUserStorage()
    void unsubscribeBrowserPush()
  }
  cachedUsername = username
  writeToStorage(username)
  try {
    window.localStorage.setItem(LAST_USERNAME_STORAGE_KEY, username)
  } catch {
    // See writeToStorage: just won't prefill next time.
  }
  emit()
}

/** The name as stored right now, which another tab may have changed. */
export function readPersistedUsername(): string | null {
  return readFromStorage()
}

// Outlives a logout, unlike getStoredUsername: a prefill convenience, not a session signal.
export function getLastUsername(): string {
  try {
    return window.localStorage.getItem(LAST_USERNAME_STORAGE_KEY) ?? ''
  } catch {
    return ''
  }
}

/** Remove the prefill only. An active session belongs to the server. */
export function forgetLastUsername(): void {
  try {
    window.localStorage.removeItem(LAST_USERNAME_STORAGE_KEY)
  } catch {
    // Storage may be blocked. The form can still clear its current value.
  }
}

export function clearStoredUsername(): void {
  cachedUsername = null
  writeToStorage(null)
  emit()
}

// For useSyncExternalStore (hooks/useAuthUsername.ts): notifies listeners
// whenever setStoredUsername/clearStoredUsername runs, so any component
// reading the username (the app shell's nav) re-renders on login/logout
// without needing a shared React context provider for something this
// small.
export function subscribeStoredUsername(listener: Listener): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}
