import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useNodeListOptional } from '@/queries/nodes'
import { useRenewNodeCert } from '@/queries/nodeTrust'
import { ActionError } from './shared'

export function RenewNodeCertAction({ nodeId }: { nodeId: string }) {
  const { can } = useAbilities()
  if (!can('root')) return null
  return <Renew nodeId={nodeId} />
}

function Renew({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('fixServers')
  const node = useNodeListOptional().data?.find((n) => n.id === nodeId)
  const renew = useRenewNodeCert()
  const state = node?.cert?.state
  // Expired and revoked certificates can only be fixed by re-enrolling.
  if (!node || (state !== 'critical' && state !== 'expiring')) return null
  return (
    <>
      <Button
        size="sm"
        disabled={renew.isPending || renew.isSuccess}
        aria-label={t('nodeCert.label', { name: node.name })}
        onClick={() => {
          renew.mutate(nodeId)
        }}
      >
        {t('nodeCert.button')}
      </Button>
      {renew.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('nodeCert.requested')}
        </span>
      ) : null}
      <ActionError error={renew.error} />
    </>
  )
}

// ref: a0bcccdf7344
