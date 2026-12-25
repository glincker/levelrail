import { useTranslation } from 'react-i18next'

const REASONS = [
  'locked',
  'required',
  'plain_copy',
  'build_time',
  'expiry',
  'rotation_rule',
  'broker_route',
  'preview_value',
  'preview_excluded',
  'schedule_header',
  'pending_unclear',
  'not_stored',
  'not_allowed',
  'app_protected',
  'compose',
  'no_shared_env',
  'environment_has_key',
  'integration',
  'outside',
  'not_selected',
  'env_rules',
  'changed',
  'error',
  'not_proven',
  'secret_policy',
  'key_in_use',
  'shared_plain',
  'shared_other_value',
  'wider_scope_has_key',
  'new_app_protected',
  'nothing_to_move',
  'shared_copy',
] as const

type Reason = (typeof REASONS)[number]

function isReason(code: string): code is Reason {
  return (REASONS as readonly string[]).includes(code)
}

/** Turns a reason code of the server into a sentence; an unknown one stays readable as it is. */
export function useReuseReason() {
  const { t } = useTranslation('secretReuse')
  return (code: string, apps: string[] = []) => {
    const text = isReason(code) ? t(`reasons.${code}`) : code
    return apps.length > 0 ? `${text} (${apps.join(', ')})` : text
  }
}

// ref: 868dd42f6482
