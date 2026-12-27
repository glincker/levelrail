import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleQuestionMarkGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { useNode } from '../queries/nodes'
import type { NodeAlertState } from '../types/nodeDetail'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import type { VariantProps } from 'class-variance-authority'

type AlertStatusRow = {
  label: string
  state: NodeAlertState
}

const stateConfig: Record<
  NodeAlertState,
  {
    icon: UiIcon
    variant: VariantProps<typeof badgeVariants>['variant']
    labelKey: string
  }
> = {
  ok: {
    icon: CircleCheckGlassIcon,
    variant: 'success',
    labelKey: 'nodeStatus.ok',
  },
  firing: {
    icon: CircleAlertGlassIcon,
    variant: 'destructive',
    labelKey: 'nodeStatus.firing',
  },
  unknown: {
    icon: CircleQuestionMarkGlassIcon,
    variant: 'muted',
    labelKey: 'nodeStatus.unknown',
  },
}

// GET /api/v1/nodes/{id}'s alert_status (internal/api/nodes.go's
// handleGetNode): a live re-evaluation of whether patch_status,
// node_disk_space, or node_resource_usage is currently firing because of
// this specific node, not a rule's stored aggregate LastValue (which only
// ever names the worst node across the whole fleet, never which one).
// Absent entirely when telemetry isn't configured on this control plane.
export function NodeAlertStatusCard({ nodeId }: Readonly<{ nodeId: string }>) {
  const { data } = useNode(nodeId)
  const { t } = useTranslation('alertUi')
  const status = data.alert_status
  if (!status) return null

  const rows: AlertStatusRow[] = [
    { label: t('nodeStatus.patch'), state: status.patch_status },
    { label: t('nodeStatus.disk'), state: status.node_disk_space },
    { label: t('nodeStatus.usage'), state: status.node_resource_usage },
  ]

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('nodeStatus.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <dl className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          {rows.map((row) => {
            const {
              icon: StatusIcon,
              variant,
              labelKey,
            } = stateConfig[row.state]
            return (
              <div
                key={row.label}
                className="flex items-center justify-between gap-2"
              >
                <dt className="text-sm text-muted-foreground">{row.label}</dt>
                <dd>
                  <Badge variant={variant}>
                    <StatusIcon className="size-3.5" />
                    {t(labelKey)}
                  </Badge>
                </dd>
              </div>
            )
          })}
        </dl>
      </CardContent>
    </Card>
  )
}
