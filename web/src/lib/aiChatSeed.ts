const TTL_MS = 5 * 60_000

let pending: { message: string; expiresAt: number } | null = null

// In-memory only: a seed is meant to survive exactly one client-side
// route change (e.g. dashboard -> AI assistant), never a page reload.
// The TTL guards against a stale seed firing much later (key configured
// after the click, user returns to the page on their own).
export function setAiChatSeed(message: string): void {
  pending = { message, expiresAt: Date.now() + TTL_MS }
}

export function takeAiChatSeed(): string | null {
  const seed = pending
  pending = null
  if (!seed || seed.expiresAt < Date.now()) return null
  return seed.message
}

// A draft only fills the composer; the user decides whether to send it.
let draft: { message: string; expiresAt: number } | null = null
const draftListeners = new Set<() => void>()

export function setAiChatDraft(message: string): void {
  if (!message.trim()) return
  draft = { message: message.trim(), expiresAt: Date.now() + TTL_MS }
  draftListeners.forEach((notify) => notify())
}

export function takeAiChatDraft(): string | null {
  const taken = draft
  draft = null
  if (!taken || taken.expiresAt < Date.now()) return null
  return taken.message
}

/** Tells an already mounted composer that a new draft arrived. */
export function subscribeAiChatDraft(notify: () => void): () => void {
  draftListeners.add(notify)
  return () => {
    draftListeners.delete(notify)
  }
}

export function resetAiChatSeedForTests(): void {
  pending = null
  draft = null
}
