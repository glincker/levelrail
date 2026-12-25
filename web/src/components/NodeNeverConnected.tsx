import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { BroomGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { CheckLight } from '@/components/kit'
import { CopyCommand } from '@/components/settings/CopyCommand'
import { useBrand } from '@/hooks/useBrand'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { pollMs } from '@/lib/pollTier'
import { nodeDetailQueryOptions, useDeleteNode } from '../queries/nodes'
import type { NodeResource } from '../types/nodeDetail'

// Lazy: this module is also in the nodes list bundle for the badge.
const ReenrollNodeDialog = lazy(() =>
  import('./ReenrollNodeDialog').then((m) => ({
    default: m.ReenrollNodeDialog,
  })),
)

function isNeverConnected(node: NodeResource): boolean {
  return node.status_reason === 'enrolled_never_connected'
}

export function NodeNeverConnectedBadge({ node }: { node: NodeResource }) {
  const { t } = useTranslation('nodes')
  if (!isNeverConnected(node)) {
    return null
  }
  return (
    <Badge variant="warning" title={t('neverConnected.description')}>
      {t('neverConnected.badge')}
    </Badge>
  )
}

export function NodeNeverConnectedAlert({ node }: { node: NodeResource }) {
  const { t } = useTranslation('nodes')
  const navigate = useNavigate()
  const deleteNode = useDeleteNode()
  const brand = useBrand()
  const [waitingFor, setWaitingFor] = useState('')
  const waiting = waitingFor === node.id
  const connected = Boolean(node.last_seen_at)
  useQuery({
    ...nodeDetailQueryOptions(node.id),
    enabled: waiting && !connected,
    refetchInterval: pollMs('live'),
  })
  if (waiting && connected) {
    return (
      <Alert role="status">
        <AlertTitle>
          {t('neverConnected.connected', { name: node.name })}
        </AlertTitle>
      </Alert>
    )
  }
  if (!isNeverConnected(node)) {
    return null
  }
  const agent = `${brand.ShortName.toLowerCase()}-agent`
  return (
    <Alert>
      <TriangleAlertGlassIcon
        className="size-6 text-tone-warning"
        aria-hidden="true"
      />
      <AlertTitle>{t('neverConnected.title')}</AlertTitle>
      <AlertDescription>
        <ul className="mt-1 space-y-2">
          <CheckLight
            state="pass"
            label={t('neverConnected.token')}
            stateText={t('neverConnected.tokenState')}
          >
            {t('neverConnected.tokenFix')}
          </CheckLight>
          <CheckLight
            state="fail"
            label={t('neverConnected.agent')}
            stateText={t('neverConnected.agentState')}
          >
            {t('neverConnected.agentFix')}
          </CheckLight>
          <CheckLight
            state="unchecked"
            label={t('neverConnected.host')}
            stateText={t('neverConnected.hostState')}
          >
            {t('neverConnected.hostFix')}
          </CheckLight>
        </ul>
      </AlertDescription>
      <div className="mt-3 min-w-0">
        <CopyCommand
          label={t('neverConnected.logs')}
          command={`journalctl -u ${agent} -n 50 || docker logs --tail 50 ${agent}`}
        />
      </div>
      {waiting ? (
        <p role="status" className="mt-3 text-sm text-muted-foreground">
          {t('neverConnected.waiting')}
        </p>
      ) : null}
      <div className="mt-3 flex flex-wrap items-center gap-3">
        <Suspense fallback={null}>
          <ReenrollNodeDialog
            node={node}
            triggerLabel={t('neverConnected.newCommand')}
            onCreated={() => {
              setWaitingFor(node.id)
            }}
          />
        </Suspense>
        <Button
          type="button"
          size="sm"
          disabled={deleteNode.isPending}
          onClick={() => {
            deleteNode.mutate(node.id, {
              onSuccess: () => {
                toast.add({
                  title: t('neverConnected.cleanedUp', { name: node.name }),
                  type: 'success',
                })
                void navigate({ to: '/nodes' })
              },
            })
          }}
        >
          <BroomGlassIcon className="size-5" aria-hidden="true" />
          {deleteNode.isPending
            ? t('neverConnected.cleaningUp')
            : t('neverConnected.cleanUp')}
        </Button>
        {deleteNode.isError ? (
          <span role="alert" className="text-destructive text-sm">
            {deleteNode.error.message}
          </span>
        ) : null}
      </div>
    </Alert>
  )
}
