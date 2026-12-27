const KEY = 'stale-chunk-reload'

// A second failure inside this window means reloading did not help.
const retryMs = () =>
  Number(import.meta.env.VITE_STALE_CHUNK_RETRY_MS ?? 60_000)

// A down server fails a chunk load too, and reloading then would lose the app.
async function serverAnswers(): Promise<boolean> {
  try {
    return (await fetch('/', { cache: 'no-store' })).ok
  } catch {
    return false
  }
}

export async function reloadIfStale(
  reload: () => void = () => window.location.reload(),
): Promise<boolean> {
  if (!(await serverAnswers())) return false
  try {
    const last = Number(sessionStorage.getItem(KEY) ?? 0)
    if (Date.now() - last < retryMs()) return false
    sessionStorage.setItem(KEY, String(Date.now()))
  } catch {
    // Without storage a loop cannot be ruled out, so leave the page alone.
    return false
  }
  reload()
  return true
}

/** An upgrade replaces the hashed chunks that open tabs still ask for. */
export function installStaleChunkReload(): void {
  window.addEventListener('vite:preloadError', () => {
    void reloadIfStale()
  })
}

// ref: c0657debf4e4
