import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { EmailDelivery } from './emailSettings'
import { readSignal } from '../lib/apiRequest'

const raw = Number(import.meta.env.VITE_INVITE_MAIL_POLL_MS)
const POLL_MS = Number.isFinite(raw) && raw > 0 ? raw : 2000
const rawTries = Number(import.meta.env.VITE_INVITE_MAIL_POLL_TRIES)
const POLL_TRIES = Number.isFinite(rawTries) && rawTries > 0 ? rawTries : 15

// The send runs after the create response, so the log is the only proof it happened. Root only.
export function useInviteDelivery(
  email: string,
  since: string,
  enabled: boolean,
) {
  return useQuery({
    queryKey: ['email-settings', 'invite-delivery', email, since],
    enabled,
    retry: false,
    meta: { errorToast: false },
    queryFn: async ({ signal }): Promise<EmailDelivery | null> => {
      const params = new URLSearchParams({ q: email, limit: '5' })
      const res = await fetch(
        `/api/v1/settings/email/deliveries?${params.toString()}`,
        { signal: readSignal(signal) },
      )
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `email log failed: ${res.status}`),
        )
      }
      const page = (await res.json()) as { deliveries?: EmailDelivery[] }
      // Second-resolution timestamps: allow a little skew around the invite.
      const from = new Date(since).getTime() - 5000
      return (
        page.deliveries?.find(
          (d) => d.to === email && new Date(d.created_at).getTime() >= from,
        ) ?? null
      )
    },
    refetchInterval: (query) =>
      query.state.error ||
      query.state.data ||
      query.state.dataUpdateCount >= POLL_TRIES
        ? false
        : POLL_MS,
  })
}
