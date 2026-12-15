import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { useNodesInMaintenance } from '../../queries/nodeMaintenance'

/** NodeMaintenanceBadge shows on a node row while the node is inside a maintenance window. */
export function NodeMaintenanceBadge({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('nodeMaintenance')
  const inWindow = useNodesInMaintenance()
  if (!inWindow.has(nodeId)) return null
  return <Badge variant="warning">{t('badge')}</Badge>
}

// ref: 85d6bf7e5a46
