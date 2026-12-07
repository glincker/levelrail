import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { useRuntimeSettings } from '../../queries/runtimeSettings'

const MIN_VERSION_KEY = 'ingress.tls_min_version'
const CIPHER_PROFILE_KEY = 'ingress.tls_cipher_profile'

// Read-only: the policy is edge-wide, so it is changed in runtime settings.
export function DomainTlsPolicyRow() {
  const { t } = useTranslation('domains')
  const { data } = useRuntimeSettings([MIN_VERSION_KEY, CIPHER_PROFILE_KEY])
  const min = data?.settings.find((s) => s.key === MIN_VERSION_KEY)
  const profile = data?.settings.find((s) => s.key === CIPHER_PROFILE_KEY)
  if (!min || !profile) return null
  const compatible = String(profile.value) === 'compatible'
  return (
    <div className="flex flex-wrap items-center gap-2 text-sm">
      <span className="text-muted-foreground">{t('tlsPolicy.label')}</span>
      <Badge variant="muted">
        {t('tlsPolicy.min', { version: String(min.value) })}
      </Badge>
      <Badge variant={compatible ? 'accent' : 'muted'}>
        {t(`tlsPolicy.profile.${compatible ? 'compatible' : 'modern'}`)}
      </Badge>
    </div>
  )
}

// ref: b4f63ecd969a
