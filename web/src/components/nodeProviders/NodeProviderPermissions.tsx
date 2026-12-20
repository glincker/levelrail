import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import type { NodeProviderMethod } from '../../types/nodeProvision'
import { nodeProviderEntry } from '@/lib/nodeProviders/registry'

// Least privilege shown inside the dialog so an operator can scope the
// credential before pasting it, not after.
export function NodeProviderPermissions({
  provider,
  method,
}: {
  provider: string
  method: NodeProviderMethod
}) {
  const { t } = useTranslation('settings')
  const permissionKey = nodeProviderEntry(provider)?.permissionKey
  if (!permissionKey) return null
  return (
    <section
      aria-label={t('nodeProviders.permissionsTitle')}
      className="space-y-1 rounded-lg border border-border bg-muted/30 p-3 text-xs"
    >
      <h3 className="flex items-center gap-1.5 text-sm font-medium">
        <ShieldCheckGlassIcon
          aria-hidden="true"
          className="size-5 text-tone-success"
        />
        {t('nodeProviders.permissionsTitle')}
      </h3>
      <p className="text-muted-foreground">{t(permissionKey)}</p>
      {provider === 'aws' && method === 'assume_role' ? (
        <p className="text-muted-foreground">
          {t('nodeProviders.permissions.awsRole')}
        </p>
      ) : null}
    </section>
  )
}
