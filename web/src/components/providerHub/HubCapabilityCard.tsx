import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { CapabilityMatrix } from '@/components/nodeProviders/CapabilityMatrix'
import {
  providerReadinessKey,
  useProviderReadiness,
} from '@/queries/providerReadiness'

export const HUB_CAPABILITY_ANCHOR = 'hub-capabilities'

/** Permission matrix for a connected provider; renders nothing when the server reports none. */
export function HubCapabilityCard({ provider }: { provider: string }) {
  const { t } = useTranslation('extensions')
  const qc = useQueryClient()
  const q = useProviderReadiness(provider)
  const caps = q.data ?? []
  if (caps.length === 0) return null
  return (
    <div id={HUB_CAPABILITY_ANCHOR} aria-label={t('capabilities.title')}>
      <CapabilityMatrix
        capabilities={caps}
        rechecking={q.isFetching}
        onRecheck={() =>
          void qc.refetchQueries({ queryKey: providerReadinessKey(provider) })
        }
      />
    </div>
  )
}

// ref: 368bf6ee6e74
