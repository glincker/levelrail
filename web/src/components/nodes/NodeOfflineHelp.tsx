import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { formatDateTime } from '@/lib/formatDate'
import type { NodeResource } from '@/types/nodeDetail'
import { AgentLogCommand } from './AgentLogCommand'

const ReenrollNodeDialog = lazy(() =>
  import('../ReenrollNodeDialog').then((m) => ({
    default: m.ReenrollNodeDialog,
  })),
)

// A node that never connected has its own alert (NodeNeverConnectedAlert).
export function NodeOfflineHelp({ node }: { node: NodeResource }) {
  const { t } = useTranslation('nodes')
  if (
    node.status !== 'offline' ||
    node.status_reason === 'enrolled_never_connected'
  ) {
    return null
  }
  const seen = formatDateTime(node.last_seen_at)
  return (
    <Alert variant="warning">
      <TriangleAlertGlassIcon aria-hidden="true" />
      <AlertTitle>{t('offlineHelp.title')}</AlertTitle>
      <AlertDescription className="space-y-3">
        <p>
          {seen
            ? t('offlineHelp.lastSeen', { time: seen })
            : t('offlineHelp.lastSeenUnknown')}
        </p>
        <p>{t('offlineHelp.body')}</p>
        <AgentLogCommand />
        <Suspense fallback={null}>
          <ReenrollNodeDialog
            node={node}
            triggerLabel={t('neverConnected.newCommand')}
          />
        </Suspense>
      </AlertDescription>
    </Alert>
  )
}

// ref: 3acecafde19b
