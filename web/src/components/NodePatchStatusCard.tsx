import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleQuestionMarkGlassIcon,
  TriangleAlertGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { useNodePatchStatus } from '../queries/nodes'
import { useNodeOSUpdates, useSetNodeOSUpdates } from '../queries/nodePatch'
import type { NodePatchStatusResource } from '../types/nodeDetail'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge, type badgeVariants } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import type { VariantProps } from 'class-variance-authority'
import { formatDateTime } from '@/lib/formatDate'

const NodePatchDialog = lazy(() => import('./nodes/NodePatchDialog'))
const NodePatchRuns = lazy(() => import('./nodes/NodePatchRuns'))

type PatchState = 'loading' | 'unknown' | 'up-to-date' | 'updates' | 'security'

type PatchStatusConfig = {
  icon: UiIcon
  variant: VariantProps<typeof badgeVariants>['variant']
  labelKey: 'checking' | 'unknown' | 'upToDate' | 'updates'
}

function resolvePatchState(
  isPending: boolean,
  isError: boolean,
  data: NodePatchStatusResource | undefined,
): PatchState {
  if (isPending) return 'loading'
  if (isError || !data?.checked) return 'unknown'
  if (data.total === 0) return 'up-to-date'
  if (data.security > 0) return 'security'
  return 'updates'
}

// GET /api/v1/nodes/{id}/patch-status (internal/api/node_patch_status.go):
// one current fact ("3 updates available, 1 security"), read from the latest
// sample rather than the generic metrics time-series.
function patchStatusConfig(state: PatchState): PatchStatusConfig {
  switch (state) {
    case 'loading':
      return {
        icon: CircleQuestionMarkGlassIcon,
        variant: 'muted',
        labelKey: 'checking',
      }
    case 'unknown':
      return {
        icon: CircleQuestionMarkGlassIcon,
        variant: 'muted',
        labelKey: 'unknown',
      }
    case 'up-to-date':
      return {
        icon: CircleCheckGlassIcon,
        variant: 'success',
        labelKey: 'upToDate',
      }
    case 'security':
      return {
        icon: CircleAlertGlassIcon,
        variant: 'destructive',
        labelKey: 'updates',
      }
    default:
      return {
        icon: TriangleAlertGlassIcon,
        variant: 'warning',
        labelKey: 'updates',
      }
  }
}

// The root only opt in that lets this control plane update another server.
function RemoteUpdatesToggle({
  nodeId,
  checked,
}: Readonly<{ nodeId: string; checked: boolean }>) {
  const { t } = useTranslation('nodePatch')
  const save = useSetNodeOSUpdates(nodeId)
  return (
    <div className="space-y-1">
      <div className="flex items-center gap-2">
        <RoleGate ability="root">
          <Switch
            id="node-os-updates"
            size="sm"
            checked={checked}
            disabled={save.isPending}
            onCheckedChange={(value: boolean) => save.mutate(value)}
            aria-describedby="node-os-updates-hint"
          />
        </RoleGate>
        <label htmlFor="node-os-updates" className="text-sm font-medium">
          {t('allowRemote')}
        </label>
      </div>
      <p id="node-os-updates-hint" className="text-xs text-muted-foreground">
        {t('allowRemoteHint')}
      </p>
      {save.isError ? (
        <p role="alert" className="text-xs text-tone-danger">
          {t('allowRemoteFailed')}
        </p>
      ) : null}
    </div>
  )
}

interface Props {
  nodeId: string
  nodeName: string
  isLocal: boolean
}

export function NodePatchStatusCard({
  nodeId,
  nodeName,
  isLocal,
}: Readonly<Props>) {
  const { t } = useTranslation('nodePatch')
  const { data, isPending, isError } = useNodePatchStatus(nodeId)
  const [previewOpen, setPreviewOpen] = useState(false)
  const state = resolvePatchState(isPending, isError, data)
  const { icon: StatusIcon, variant, labelKey } = patchStatusConfig(state)
  const count = data?.checked ? data.total : 0
  const remote = useNodeOSUpdates(nodeId, !isLocal).data
  const allowed = remote?.enabled === true
  const patchable = isLocal || (allowed && remote.supported)

  return (
    <Card id="node-patching">
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant={variant}>
            <StatusIcon className="size-3.5" />
            {t(labelKey, { count })}
          </Badge>
          {state === 'security' && data ? (
            <Badge variant="destructive">
              {t('security', { count: data.security })}
            </Badge>
          ) : null}
          {data?.checked_at ? (
            <span className="text-xs text-muted-foreground">
              {t('checkedAt', {
                time: formatDateTime(new Date(data.checked_at)),
              })}
            </span>
          ) : null}
          {patchable ? (
            <span className="ml-auto">
              <RoleGate ability="root">
                <Button
                  type="button"
                  size="sm"
                  onClick={() => setPreviewOpen(true)}
                >
                  {t('preview')}
                </Button>
              </RoleGate>
            </span>
          ) : null}
        </div>
        {isLocal ? null : remote?.supported ? (
          <RemoteUpdatesToggle nodeId={nodeId} checked={allowed} />
        ) : null}
        {patchable ? (
          <Suspense fallback={<Skeleton className="h-10 w-full" />}>
            <NodePatchRuns nodeId={nodeId} />
          </Suspense>
        ) : (
          <p className="text-xs text-muted-foreground">
            {remote && !remote.supported
              ? t('remoteUnsupported')
              : t('remoteNote')}
          </p>
        )}
      </CardContent>
      {previewOpen ? (
        <Suspense fallback={null}>
          <NodePatchDialog
            nodeId={nodeId}
            nodeName={nodeName}
            remote={!isLocal}
            onClose={() => setPreviewOpen(false)}
          />
        </Suspense>
      ) : null}
    </Card>
  )
}
