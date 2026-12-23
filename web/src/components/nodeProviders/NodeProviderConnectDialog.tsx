import { useState, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { cloudProviderFor } from '../../lib/cloudProviderBrand'
import { UrlDialog } from '../kit/UrlDialog'
import { ManualEnrollFields } from '../AddNodeDialog'
import type { UrlDialogControls } from '../kit/useUrlDialog'
import type { NodeProviderResource } from '../../types/nodeProvision'
import { CONNECT_DIALOG_PARAMS } from './connectDialogParams'
import { useProviderCatalog } from '../../queries/providerCatalog'
import { ProviderModalHeader } from './ProviderModalHeader'
import { NodeProviderForm } from './NodeProviderForm'
import { OracleCredentialForm } from './OracleCredentialForm'
import { PluginCredentialForm } from './PluginCredentialForm'
import { ProviderFaultBoundary } from './ProviderFault'

// One credential dialog for the Cloud providers list and the provider landing page.
export function NodeProviderConnectDialog({
  provider,
  label,
  dialog,
  returnFocusRef,
}: {
  provider: NodeProviderResource
  label: string
  dialog: UrlDialogControls
  returnFocusRef: RefObject<HTMLButtonElement | null>
}) {
  const { t } = useTranslation(['settings', 'nodes'])
  const [addingNode, setAddingNode] = useState(false)
  const catalog = useProviderCatalog().data
  const hasConsoleLink = catalog?.some(
    (e) => e.id === provider.provider && e.links.consoleHome !== '',
  )
  // The header's console link replaces the static token link once the API sends one.
  const tokenUrl = hasConsoleLink
    ? ''
    : (cloudProviderFor(provider.provider)?.tokenUrl ?? '')
  return (
    <UrlDialog
      value={provider.provider}
      ownedParams={CONNECT_DIALOG_PARAMS}
      returnFocusRef={returnFocusRef}
      title={
        addingNode
          ? t('nodeProviders.addNodeTitle', { provider: label })
          : t('nodeProviders.sheetTitle', { provider: label })
      }
      size={provider.provider === 'oracle' ? 'xl' : 'lg'}
      aside={
        addingNode ? undefined : (
          <>
            <ProviderModalHeader providerId={provider.provider} />
            {tokenUrl ? (
              <a
                href={tokenUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex min-h-8 items-center gap-1.5 rounded-full border border-border bg-(--glinr-accent-soft) px-3 py-1 text-xs font-medium text-(--glinr-accent-fg) focus-visible:ring-2 focus-visible:ring-(--glinr-accent-ring) focus-visible:outline-none"
              >
                {t('nodeProviders.whereToFind')}
                <ExternalLinkGlassIcon size="1.2em" aria-hidden="true" />
              </a>
            ) : null}
          </>
        )
      }
      description={
        addingNode
          ? t('nodeProviders.addNodeDescription')
          : t('nodeProviders.sheetDescription')
      }
    >
      {addingNode ? (
        <div className="space-y-3">
          <p className="rounded-lg border border-border bg-muted/30 p-3 text-xs text-muted-foreground">
            {t('nodeProviders.firewallGuidance')}
          </p>
          <ManualEnrollFields
            onDone={() => setAddingNode(false)}
            onBack={() => setAddingNode(false)}
          />
        </div>
      ) : null}
      {addingNode ? null : provider.plugin ? (
        <ProviderFaultBoundary provider={provider.provider}>
          <PluginCredentialForm
            provider={provider.provider}
            entry={catalog?.find((e) => e.id === provider.provider)}
            fields={
              catalog?.find((e) => e.id === provider.provider)
                ?.credentialFields ?? []
            }
            onSaved={dialog.close}
            onCancel={dialog.close}
            showHeader={false}
          />
        </ProviderFaultBoundary>
      ) : provider.provider === 'oracle' ? (
        <OracleCredentialForm
          provider={provider}
          label={label}
          onSaved={dialog.close}
        />
      ) : (
        <ProviderFaultBoundary provider={provider.provider}>
          <NodeProviderForm
            provider={provider}
            label={label}
            onSaved={dialog.close}
            onAddNode={
              provider.provider === 'custom'
                ? () => setAddingNode(true)
                : undefined
            }
          />
        </ProviderFaultBoundary>
      )}
    </UrlDialog>
  )
}
