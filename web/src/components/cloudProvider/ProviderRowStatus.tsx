import { useTranslation } from 'react-i18next'
import { capabilitySummary } from '../../lib/providerCapabilities'
import { useProviderCapabilities } from '../../queries/providerCapabilities'
import { TruncatedText } from '@/components/ui/TruncatedText'

// One short line under a connected provider: only real API data, never a guess.
export function ProviderRowStatus({
  provider,
}: Readonly<{ provider: string }>) {
  const { t } = useTranslation('cloudProvider')
  const caps = useProviderCapabilities(provider, provider !== 'custom')
  if (caps.isPending) return <p aria-hidden="true" className="h-4" />
  const text =
    caps.data && caps.data.capabilities.length > 0
      ? t('capabilities.rowSummary', capabilitySummary(caps.data))
      : t('capabilities.notChecked')
  return (
    <TruncatedText
      as="p"
      text={text}
      className="truncate text-xs text-muted-foreground"
    />
  )
}
