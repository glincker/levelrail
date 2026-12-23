import type { DomainCheckResult } from '../queries/domainCheck'

export type DomainNextStep =
  'diagnose' | 'get_certificate' | 'open_site' | 'none'

// Only the fields a domain row already holds from its DNS check.
export type DomainNextStepState = Pick<
  Partial<DomainCheckResult>,
  'status' | 'proxy_certificate'
>

// Missing status means the check has not answered yet, so no primary is shown.
export function domainNextStep(
  state: DomainNextStepState | null | undefined,
): DomainNextStep {
  const status = state?.status
  if (!status) return 'none'
  if (status !== 'connected') return 'diagnose'
  const certificate = state?.proxy_certificate?.status
  if (certificate === 'healthy' || certificate === 'expiring_soon') {
    return 'open_site'
  }
  return 'get_certificate'
}

// ref: d710aba8cce8
