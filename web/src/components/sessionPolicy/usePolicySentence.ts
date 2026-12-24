import { useTranslation } from 'react-i18next'
import { formatSpan } from './policyModel'

/** "Signed out after 8 hours without activity, or 24 hours after sign-in." for limits in milliseconds, 0 being off. */
export function usePolicySentence() {
  const { t, i18n } = useTranslation('sso')
  return ({
    idle,
    lifetime,
    you = false,
  }: {
    idle: number
    lifetime: number
    /** Address the reader, for their own session. */
    you?: boolean
  }) => {
    const hasIdle = idle > 0 && (!(lifetime > 0) || idle < lifetime)
    const kind = hasIdle ? (lifetime > 0 ? 'both' : 'idle') : 'lifetime'
    const who = you ? 'you' : 'people'
    if (!hasIdle && !(lifetime > 0)) return t(`policy.sentence.${who}.none`)
    return t(`policy.sentence.${who}.${kind}`, {
      idle: hasIdle ? formatSpan(idle, i18n.language) : '',
      lifetime: lifetime > 0 ? formatSpan(lifetime, i18n.language) : '',
    })
  }
}
