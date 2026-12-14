import type { TFunction } from 'i18next'
import { hubStepUpMessage } from '../../../hooks/useHubStepUp'
import { hasCode } from '../../../queries/cloudflareApi'

// Maps documented certificate error codes to a translated line.
export function certErrorMessage(
  e: unknown,
  t: TFunction<'cloudflareHub'>,
): string {
  if (hasCode(e, 'install_required')) return t('certs.err.installRequired')
  if (hasCode(e, 'domain_cert_root_required'))
    return t('certs.err.rootRequired')
  if (hasCode(e, 'invalid_certificate'))
    return t('certs.err.invalidCertificate')
  if (hasCode(e, 'invalid_zone_id') || hasCode(e, 'invalid_request'))
    return t('certs.err.invalidRequest')
  if (hasCode(e, 'not_found')) return t('certs.err.notFound')
  if (hasCode(e, 'not_available')) return t('certs.err.notAvailable')
  return hubStepUpMessage(e, t)
}

// ref: 43e683ec1f45
