import { useTranslation } from 'react-i18next'
import { InfoGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { NodeResource } from '../../types/nodeDetail'
import { TrustItem } from './TrustItem'

// What a Windows node cannot do, from ADR 093 ("stated plainly").
// Keep in step with windowsNodeLimits in cmd/levelrail-cli/nodes_get.go.
const WINDOWS_NODE_LIMITS = [
  'linuxOnly',
  'noNetworkEnforcement',
  'noVolumeBrowsing',
  'noMesh',
  'slowBindMounts',
] as const

// OS, arch and container runtime for one node, plus the Windows limits notice.
export function NodePlatformCard({ node }: { node: NodeResource }) {
  const { t } = useTranslation('nodes')
  const { agent } = node
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('platform.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <dl className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <TrustItem label={t('platform.os')}>
            {agent?.os
              ? `${agent.os}/${agent.arch ?? ''}`
              : t('agent.notReported')}
          </TrustItem>
          <TrustItem label={t('platform.runtime')}>
            {agent?.runtime_kind || t('agent.notReported')}
          </TrustItem>
        </dl>
        {agent?.os === 'windows' ? (
          <Alert variant="info">
            <InfoGlassIcon aria-hidden size="1.7em" />
            <AlertTitle>{t('platform.windowsLimits.title')}</AlertTitle>
            <AlertDescription>
              <ul className="list-disc space-y-1 pl-4">
                {WINDOWS_NODE_LIMITS.map((key) => (
                  <li key={key}>{t(`platform.windowsLimits.${key}`)}</li>
                ))}
              </ul>
            </AlertDescription>
          </Alert>
        ) : null}
      </CardContent>
    </Card>
  )
}
