// Why the server ended the session, read from the refusal that carried it.
// Only these known codes are kept, so server text is never echoed.
const REASONS = {
  session_idle_timeout: 'idle',
  session_max_lifetime: 'lifetime',
  session_evicted: 'evicted',
  session_rebind_required: 'moved',
} as const

export type SessionEndReason = (typeof REASONS)[keyof typeof REASONS]

let current: SessionEndReason | undefined

export function sessionEndReason(): SessionEndReason | undefined {
  return current
}

export function clearSessionEndReason(): void {
  current = undefined
}

async function note(res: Response): Promise<void> {
  try {
    const body = (await res.clone().json()) as { code?: unknown } | null
    const code = body?.code
    if (typeof code === 'string' && Object.hasOwn(REASONS, code)) {
      current = REASONS[code as keyof typeof REASONS]
    }
  } catch {
    // A refusal without a JSON body says nothing about why.
  }
}

/** Only the first refusal carries the code, so every API 401 is looked at before its caller sees it. */
export function watchSessionEnd(base: typeof fetch): typeof fetch {
  return async (input, init) => {
    const res = await base(input, init)
    if (res.status === 401) await note(res)
    return res
  }
}

// ref: 607a92cbc787
