import type { ComponentProps } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ApiError } from '../../lib/apiError'
import { formatAbsoluteTime } from '../../lib/relativeTime'
import {
  needsLifecycleAttention,
  useNodeProvisions,
} from '../../queries/nodeProvision'
import { nodeListQueryOptions } from '../../queries/nodes'
import type { NodeResource } from '../../types/nodeDetail'
import type {
  ServerLifecycle,
  ServerLifecycleState,
} from '../../types/nodeProvision'
import { LoadError } from '../LoadError'
import { CheckDestroyAgain } from './DestroyServerAction'
import { SSHInstallRows } from './SSHInstallRows'

const VARIANT: Record<
  ServerLifecycleState,
  ComponentProps<typeof Badge>['variant']
> = {
  creating: 'info',
  enrolling: 'info',
  ready: 'success',
  offline: 'destructive',
  cordoned: 'warning',
  draining: 'warning',
  drained: 'warning',
  deleting: 'warning',
  delete_failed: 'destructive',
  failed: 'destructive',
  deleted: 'muted',
}

export function ServerLifecycleChip({
  lifecycle,
}: Readonly<{ lifecycle: Pick<ServerLifecycle, 'state' | 'since'> }>) {
  const { t } = useTranslation('nodes')
  const { state, since } = lifecycle
  // A newer control plane may report a state this build does not know.
  if (!(state in VARIANT)) return null
  return (
    <Badge
      variant={VARIANT[state]}
      title={
        since
          ? t('lifecycle.since', { when: formatAbsoluteTime(since) })
          : undefined
      }
    >
      {t(`lifecycle.state.${state}`)}
    </Badge>
  )
}

// Falls back to the cordon flag for responses that carry no lifecycle.
export function NodeLifecycleChip({
  node,
}: Readonly<{ node: Pick<NodeResource, 'lifecycle' | 'schedulable'> }>) {
  if (node.lifecycle) return <ServerLifecycleChip lifecycle={node.lifecycle} />
  return node.schedulable ? null : (
    <ServerLifecycleChip lifecycle={{ state: 'cordoned' }} />
  )
}

// What the provider last said about a delete, and the retry when it failed.
export function ServerDeleteDetail({
  lifecycle,
  provisionId,
  name,
}: Readonly<{
  lifecycle: ServerLifecycle
  provisionId: string
  name: string
}>) {
  const { t } = useTranslation('nodes')
  const failed = lifecycle.state === 'delete_failed'
  return (
    <div className="space-y-2 text-xs text-muted-foreground">
      <p className="break-words">
        {failed
          ? t('lifecycle.failedReason', { reason: lifecycle.reason ?? '' })
          : t('lifecycle.providerAnswer', {
              answer: lifecycle.provider_answer ?? '',
            })}
      </p>
      {lifecycle.since ? (
        <p>
          {t('lifecycle.since', { when: formatAbsoluteTime(lifecycle.since) })}
        </p>
      ) : null}
      {failed ? (
        <CheckDestroyAgain
          provisionId={provisionId}
          name={name}
          label={t('lifecycle.tryAgain')}
        />
      ) : null}
    </div>
  )
}

export function NodeDeleteNotice({
  node,
}: Readonly<{ node: Pick<NodeResource, 'name' | 'lifecycle'> }>) {
  const { t } = useTranslation('nodes')
  const lifecycle = node.lifecycle
  if (!lifecycle?.provision_id) return null
  if (lifecycle.state !== 'deleting' && lifecycle.state !== 'delete_failed') {
    return null
  }
  const failed = lifecycle.state === 'delete_failed'
  return (
    <Alert variant={failed ? 'destructive' : 'default'}>
      <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      <AlertTitle>
        {t(failed ? 'lifecycle.failedTitle' : 'lifecycle.deletingTitle')}
      </AlertTitle>
      <AlertDescription>
        <ServerDeleteDetail
          lifecycle={lifecycle}
          provisionId={lifecycle.provision_id}
          name={node.name}
        />
      </AlertDescription>
    </Alert>
  )
}

// Servers that have no settled node to show in the list: cloud and SSH installs.
export function UnsettledServersCard() {
  return (
    <>
      <CloudServersCard />
      <SSHInstallRows />
    </>
  )
}

// Cloud servers on their way in or out, and failed creates that still have a row.
function CloudServersCard() {
  const { t } = useTranslation(['nodes', 'serverInstalls'])
  const nodes = useQuery({ ...nodeListQueryOptions(), retry: false })
  const provisions = useNodeProvisions()
  if (provisions.isError && !provisions.data) {
    // Without the right to read provisions there is nothing to act on here.
    if (
      provisions.error instanceof ApiError &&
      [401, 403, 501].includes(provisions.error.status)
    ) {
      return null
    }
    return (
      <LoadError
        title={t('lifecycle.loadError', { message: provisions.error.message })}
        error={provisions.error}
        onRetry={() => void provisions.refetch()}
      />
    )
  }
  const nodeNames = new Set((nodes.data ?? []).map((n) => n.name))
  const rows = (provisions.data ?? [])
    .filter(needsLifecycleAttention)
    .filter((p) => p.lifecycle?.state !== 'failed' || !nodeNames.has(p.name))
  if (rows.length === 0) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle>
          {t('lifecycle.cardTitle', { count: rows.length })}
        </CardTitle>
        <CardDescription>{t('lifecycle.cardDescription')}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="divide-y divide-border">
          {rows.map((p) => (
            <li key={p.id} className="space-y-1.5 py-2 first:pt-0 last:pb-0">
              <span className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-medium">{p.name}</span>
                <span className="text-xs text-muted-foreground">
                  {[p.provider, p.region].filter(Boolean).join(' ')}
                </span>
                {p.lifecycle ? (
                  <ServerLifecycleChip lifecycle={p.lifecycle} />
                ) : null}
              </span>
              {p.lifecycle?.state === 'deleting' ||
              p.lifecycle?.state === 'delete_failed' ? (
                <ServerDeleteDetail
                  lifecycle={p.lifecycle}
                  provisionId={p.id}
                  name={p.name}
                />
              ) : null}
              {p.lifecycle?.state === 'failed' ? (
                <div className="space-y-1.5 text-xs text-muted-foreground">
                  <p className="break-words">
                    {t('serverInstalls:reason', {
                      reason: p.failure_reason ?? p.lifecycle.reason ?? '',
                    })}
                  </p>
                  <CheckDestroyAgain
                    provisionId={p.id}
                    name={p.name}
                    label={t('serverInstalls:remove')}
                  />
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: e786fd074914
