import type { RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { BrandTile } from '@/components/BrandLogoBadge'
import { ModalShell } from '@/components/ui/modal-shell'
import { NodeProviderForm } from '@/components/nodeProviders/NodeProviderForm'
import { OracleCredentialForm } from '@/components/nodeProviders/OracleCredentialForm'
import { PluginCredentialForm } from '@/components/nodeProviders/PluginCredentialForm'
import { ProviderFaultBoundary } from '@/components/nodeProviders/ProviderFault'
import { providerDisplayName } from '@/lib/nodeProviders/displayName'
import { nodeProviderBrand } from '@/lib/providerBrands'
import type { ProviderHub } from '@/lib/providerHub'
import { useNodeProviders } from '@/queries/nodeProvision'
import { useProviderCatalog } from '@/queries/providerCatalog'

// Rotate and update share one dialog: same credential form, different title and toast.
export function HubCredentialDialog({
  hub,
  mode,
  open,
  onOpenChange,
  returnFocusRef,
}: {
  hub: ProviderHub
  mode: 'rotate' | 'update'
  open: boolean
  onOpenChange: (open: boolean) => void
  returnFocusRef: RefObject<HTMLElement | null>
}) {
  const { t } = useTranslation('extensions', { keyPrefix: 'hubActions' })
  const id = hub.provider.id
  const name = providerDisplayName(hub.provider)
  const catalog = useProviderCatalog().data
  const entry = catalog?.find((e) => e.id === id)
  const resource = useNodeProviders().data?.find((p) => p.provider === id)
  const brand = nodeProviderBrand(id) || entry?.logo || ''
  const close = () => onOpenChange(false)
  const savedTitle = t(`${mode}.saved`, { name })
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t(`${mode}.title`, { name })}
      subtitle={t(`${mode}.subtitle`)}
      logo={<BrandTile name={brand} label={name} size="md" />}
      finalFocus={returnFocusRef}
    >
      {hub.plugin ? (
        <ProviderFaultBoundary provider={id}>
          <PluginCredentialForm
            provider={id}
            entry={entry}
            fields={entry?.credentialFields ?? []}
            onSaved={close}
            onCancel={close}
            showHeader={false}
            savedTitle={savedTitle}
          />
        </ProviderFaultBoundary>
      ) : resource && id === 'oracle' ? (
        <OracleCredentialForm
          provider={resource}
          label={name}
          onSaved={close}
        />
      ) : resource ? (
        <ProviderFaultBoundary provider={id}>
          <NodeProviderForm provider={resource} label={name} onSaved={close} />
        </ProviderFaultBoundary>
      ) : (
        <p className="text-sm text-muted-foreground">{t('noForm')}</p>
      )}
    </ModalShell>
  )
}

// ref: 06c888dba7c1
