// GET /api/v1/mail/cert and POST /api/v1/mail/cert/obtain
// (internal/api/mail_cert_obtain.go): the certificate the mail ports serve and its renewal.

import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { mailSend } from './mailMailboxes'

export type MailCertPhase =
  'ordering' | 'scheduled' | 'installing' | 'installed' | 'failed'

export interface MailCertRenewalState {
  supported: boolean
  auto_renew: boolean
  run_id?: string
  phase?: MailCertPhase
  pending: boolean
  installed_at?: string
  next_renewal_at?: string
  next_try_at?: string
  next_order_at?: string
  failure_code?: string
  failure?: string
  failure_detail?: string
  failure_next?: string
  left_on?: { code: string; name?: string; command: string }[]
}

export interface MailCert {
  app: string
  hostname: string
  source: string
  served: boolean
  subject?: string
  issuer?: string
  not_after?: string
  days_left: number
  self_signed: boolean
  serial?: string
  sha256?: string
  probe_error?: string
  restart_window: string
  next_step: string
  renewal?: MailCertRenewalState
}

export interface MailCertFacts {
  source?: string
  issuer?: string
  not_after?: string
  sha256?: string
}

export interface MailCertPlan {
  app: string
  hostname: string
  plan_hash: string
  ready: boolean
  needs_admin: boolean
  auto_renew: boolean
  current?: MailCertFacts
  held?: MailCertFacts
  changes: { code: string; before: string; after: string }[]
  checks: {
    code: string
    state: 'pass' | 'warn' | 'fail' | 'skipped'
    detail: string
    fix?: string
  }[]
  restart_window: string
  in_window: boolean
  email?: string
}

export interface MailCertRequest {
  app: string
  auto_renew: boolean
  restart_now: boolean
  email?: string
  acknowledge?: string[]
}

export interface MailCertRun {
  app: string
  run_id: string
  message: string
  renewal: MailCertRenewalState
}

export const mailCertKey = ['mail', 'cert'] as const

const pollRunMs = 3000

export async function fetchMailCert(): Promise<MailCert> {
  const res = await fetch('/api/v1/mail/cert')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `mail certificate failed: ${res.status}`),
    )
  }
  return (await res.json()) as MailCert
}

export const planMailCert = (req: MailCertRequest) =>
  mailSend<MailCertPlan>('POST', '/api/v1/mail/cert/obtain', {
    ...req,
    dry_run: true,
  })

export const startMailCert = (req: MailCertRequest, planHash: string) =>
  mailSend<MailCertRun>('POST', '/api/v1/mail/cert/obtain', {
    ...req,
    plan_hash: planHash,
  })

export const mailCertScope = (app: string) =>
  ({ action: 'manage', app: `mail-cert:${app}` }) as const

/** Polls only while a requested certificate is on its way. */
export function useMailCert(enabled = true) {
  return useQuery({
    queryKey: mailCertKey,
    queryFn: fetchMailCert,
    enabled,
    refetchInterval: (q) => {
      const run = q.state.data?.renewal
      return run?.pending && run.phase !== 'scheduled' ? pollRunMs : false
    },
  })
}
