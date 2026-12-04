import { EnvApiError } from './envProtection'

// POST /api/v1/users/{id}/2fa/reset: root only, answers step_up_required first.
export async function resetUserTwoFactor(id: string): Promise<void> {
  const res = await fetch(`/api/v1/users/${encodeURIComponent(id)}/2fa/reset`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: '{}',
  })
  if (res.ok) return
  const body = (await res.json().catch(() => null)) as {
    error?: string
    code?: string
  } | null
  throw new EnvApiError(
    res.status,
    body?.error ?? `reset two-factor failed: ${res.status}`,
    body?.code ?? '',
  )
}

// ref: a439b2511b2a
