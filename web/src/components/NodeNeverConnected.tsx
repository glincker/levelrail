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
import { useDeleteNode } from '../queries/nodes'
import type { NodeResource } from '../types/nodeDetail'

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
      <div className="mt-3 flex items-center gap-3">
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
