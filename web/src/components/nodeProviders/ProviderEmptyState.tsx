import { useTranslation } from 'react-i18next'
import type { NodeProviderResource } from '../../types/nodeProvision'
import { ProviderPicker } from './ProviderPicker'
import { HelpLink } from '../HelpLink'
import { OrbitScene, type OrbitRiderKind } from '../nodes/OrbitScene'
import type { BrandIconName } from '../BrandIcon'

// Rider brand keys that differ from the provider ids the API uses.
const BRAND_TO_PROVIDER: Partial<Record<BrandIconName, string>> = {
  'google-cloud': 'gcp',
}

export function ProviderEmptyState({
  providers,
  onConnect,
}: {
  providers: NodeProviderResource[]
  onConnect: (provider: string) => void
}) {
  const { t } = useTranslation('settings')
  const pick = (kind: OrbitRiderKind, brand: BrandIconName) => {
    if (kind === 'cloud') onConnect(BRAND_TO_PROVIDER[brand] ?? brand)
  }
  return (
    <section
      aria-label={t('nodeProviders.emptyTitle')}
      className="@container flex flex-col items-center gap-3 text-center"
    >
      <OrbitScene size="compact" onPick={pick} className="max-w-55" />
      <h2 className="text-base font-semibold text-foreground">
        {t('nodeProviders.emptyTitle')}
      </h2>
      <div className="flex flex-wrap items-center justify-center gap-3">
        <ProviderPicker
          providers={providers}
          label={t('nodeProviders.connectACloud')}
          onPick={onConnect}
        />
        <HelpLink
          path="/multi-cloud-provisioning"
          label={t('nodeProviders.learnMore')}
          variant="inline"
        />
      </div>
    </section>
  )
}

// ref: b9a88dccdfe3
