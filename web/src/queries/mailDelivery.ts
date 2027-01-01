// Why queued mail does not leave, and what to do about it (internal/api/mail_delivery.go).

import { keepPreviousData, useQuery } from '@tanstack/react-query'
import type { MailDnsSpec } from './mailDns'
import { mailSend } from './mailMailboxes'

export type MailCause =
  | 'port_blocked'
  | 'reverse_name'
  | 'spf'
  | 'dkim'
  | 'dmarc'
  | 'block_list'
  | 'greylisting'
  | 'unknown_address'
  | 'mailbox_full'
  | 'certificate'
  | 'rate_limit'
  | 'unknown'

export interface StuckMessage {
  id: number
  domain: string
  cause: MailCause
  attempts: number
  queued: string
  next_attempt: string
  hold: boolean
  last_try: boolean
  answer: string
}

export interface MailCauseGroup {
  cause: MailCause
  action: string
  summary: string
  next_step: string
  count: number
  held: number
  last_try: number
  oldest: string
  domains: { domain: string; count: number }[]
  messages: StuckMessage[]
  retry_at?: string
}

export type DeliveryCheckStatus =
  'pass' | 'warn' | 'fail' | 'unknown' | 'skipped'

export interface DeliveryCheckItem {
  id: string
  target: string
  status: DeliveryCheckStatus
  message: string
  value?: string
  // The exact value to put in place, and where.
  set?: string
  where?: string
}

export interface DeliveryCheck {
  checked_at: string
  checks: DeliveryCheckItem[]
  fixes: MailDnsSpec[]
  partial: boolean
}

export interface MailDelivery {
  app: string
  queue: {
    total: number
    stuck: number
    held: number
    sending: number
    truncated: boolean
    groups: MailCauseGroup[]
  }
  check: DeliveryCheck | null
  broken: DeliveryCheckItem[]
  can_act: boolean
  retry_window_minutes: number
  follow?: {
    asked: number
    left: number
    sending: number
    waiting: number
    failed: number
  }
}

export interface MailRetryResult {
  app: string
  cause: MailCause
  changed: number
  ids: number[]
  skipped_held: number
  skipped_last_try: number
  skipped_changed: number
  skipped_recent: number
  retry_at: string
}

export interface MailDropPlan {
  app: string
  count: number
  held: number
  skipped: number
  messages: StuckMessage[]
  plan_hash: string
  changed: number
}

const FOLLOW_EVERY_MS = 10_000

/** followed is the ids of the last retry; the queue is read again until each has an outcome. */
export function useMailDelivery(followed: number[], enabled = true) {
  const ids = followed.join(',')
  return useQuery({
    queryKey: ['mail', 'delivery', ids],
    queryFn: ({ signal }) =>
      mailSend<MailDelivery>(
        'GET',
        `/api/v1/mail/delivery${ids ? `?ids=${ids}` : ''}`,
        undefined,
        signal,
      ),
    enabled,
    placeholderData: keepPreviousData,
    refetchInterval: (query) => {
      const f = query.state.data?.follow
      return f && f.sending + f.waiting > 0 ? FOLLOW_EVERY_MS : false
    },
  })
}

export const checkMailDelivery = (app: string) =>
  mailSend<DeliveryCheck>('POST', '/api/v1/mail/delivery/check', { app })

export const retryMailCause = (
  app: string,
  cause: MailCause,
  ids: number[] | undefined,
  includeLastTry: boolean,
  senderDomain?: string,
) =>
  mailSend<MailRetryResult>('POST', '/api/v1/mail/queue/retry', {
    app,
    cause,
    ids,
    include_last_try: includeLastTry,
    sender_domain: senderDomain,
  })

export const planMailDrop = (app: string, ids: number[]) =>
  mailSend<MailDropPlan>('POST', '/api/v1/mail/queue/drop', {
    app,
    ids,
    dry_run: true,
  })

export const dropMail = (app: string, ids: number[], planHash: string) =>
  mailSend<MailDropPlan>('POST', '/api/v1/mail/queue/drop', {
    app,
    ids,
    plan_hash: planHash,
  })

export const mailDropScope = (app: string) =>
  ({ action: 'manage', app: `mail-queue-drop:${app}` }) as const

// ref: ad35c230e588
