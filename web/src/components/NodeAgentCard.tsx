import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../hooks/useIsRoot'
import { useNodeAgentHeld, useSetNodeAgentHold } from '../queries/nodeAgentHold'
import { useNodeTrust } from '../queries/nodeTrust'
import type { NodeResource } from '../types/nodeDetail'
import { AgentOutdatedBadge, NodeCertBadge } from './NodeCertBadge'
import { NodeLocalAgentCard } from './nodes/NodeLocalAgentCard'
import { NodeSecurityTimeline } from './nodes/NodeSecurityTimeline'
import { NodeTrustDetails } from './nodes/NodeTrustDetails'
import { CertDrillDialog } from './nodes/CertDrillDialog'
import { RenewNowDialog } from './nodes/RenewNowDialog'
import { TrustStatusLine } from './nodes/TrustStatusLine'
import { LoadError } from './LoadError'
import { ReenrollNodeDialog } from './ReenrollNodeDialog'
import { RevokeNodeCertDialog } from './RevokeNodeCertDialog'

// Agent identity on the node detail page. The control plane's own node has
// no agent link to secure and gets a plain explanation; every other node
// shows what the control plane actually verified, from real events.
export function NodeAgentCard({
  node,
  openReenroll = false,
}: {
  node: NodeResource
  openReenroll?: boolean
}) {
  const { t } = useTranslation('nodes')
  const isRoot = useIsRoot()
  const trust = useNodeTrust(node.id, isRoot && !node.is_local)
  const hold = useNodeAgentHeld(node.id, isRoot && !node.is_local)
  const setHold = useSetNodeAgentHold(node.id)
  if (node.is_local) {
    return <NodeLocalAgentCard node={node} />
  }
  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
        <CardTitle className="flex flex-wrap items-center gap-2">
          {t('agent.title')}
          <NodeCertBadge cert={node.cert} />
          <AgentOutdatedBadge agent={node.agent} />
          {isRoot && hold.held ? (
            <Badge variant="warning">{t('agentHold.held')}</Badge>
          ) : null}
        </CardTitle>
        {isRoot ? (
          <div className="flex flex-wrap items-center gap-2">
            {hold.isSuccess ? (
              <Button
                size="sm"
                variant="outline"
                loading={setHold.isPending}
                onClick={() =>
                  setHold.mutate(!hold.held, {
                    onError: (e) =>
                      toast.add({ title: e.message, type: 'error' }),
                  })
                }
              >
                {t(hold.held ? 'agentHold.release' : 'agentHold.hold')}
              </Button>
            ) : null}
            <RenewNowDialog node={node} />
            <CertDrillDialog node={node} />
            <ReenrollNodeDialog node={node} defaultOpen={openReenroll} />
            <RevokeNodeCertDialog node={node} />
          </div>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-5">
        {isRoot && hold.error ? (
          <p className="text-sm text-tone-danger">{t('agentHold.loadError')}</p>
        ) : null}
        {!isRoot ? (
          <p className="text-sm text-muted-foreground">{t('trust.rootOnly')}</p>
        ) : trust.isError ? (
          <LoadError
            title={t('trust.loadError')}
            error={trust.error}
            onRetry={() => void trust.refetch()}
          />
        ) : trust.data ? (
          <>
            <TrustStatusLine trust={trust.data} />
            <NodeTrustDetails node={node} trust={trust.data} />
            <NodeSecurityTimeline nodeId={node.id} />
          </>
        ) : (
          <p className="text-sm text-muted-foreground">{t('trust.loading')}</p>
        )}
      </CardContent>
    </Card>
  )
}
