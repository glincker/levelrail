import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  useAgentProduction,
  useAgentStatusChange,
  useIssueAgentToken,
  type AgentIdentity,
  type AgentTokenIssued,
} from '../../queries/agentIdentities'
import { AgentIssuedToken } from './AgentIssuedToken'

export interface AgentViewer {
  userId: string | null
  isAdmin: boolean
}

export function AgentIdentityActions({
  agent,
  viewer,
  cli,
  apiURL,
}: Readonly<{
  agent: AgentIdentity
  viewer: AgentViewer
  cli: string
  apiURL: string
}>) {
  const { t } = useTranslation('agentIdentities')
  const status = useAgentStatusChange()
  const production = useAgentProduction()
  const issue = useIssueAgentToken()
  const [issued, setIssued] = useState<AgentTokenIssued | null>(null)
  const isOwner = viewer.userId === agent.owner_user_id
  const live = agent.status !== 'revoked'
  const active = agent.status === 'active'
  const approved = Boolean(agent.production_approved_by)
  const canApprove =
    active &&
    agent.production_requested &&
    !approved &&
    viewer.isAdmin &&
    viewer.userId !== null &&
    !isOwner
  if (!live) return null

  const name = { name: agent.name }

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-2">
        {canApprove ? (
          <ConfirmAction
            trigger={(open) => (
              <Button size="sm" onClick={open}>
                {t('actions.approve')}
              </Button>
            )}
            title={t('approve.title', name)}
            consequences={[t('approve.consequence')]}
            confirmLabel={t('actions.approve')}
            pending={production.isPending}
            error={production.error?.message ?? null}
            onOpenChange={() => {
              production.reset()
            }}
            onConfirm={(close) => {
              production.mutate(
                { id: agent.id, approved: true },
                { onSuccess: close },
              )
            }}
          />
        ) : null}
        {active && isOwner ? (
          <ConfirmAction
            trigger={(open) => (
              <Button size="sm" variant="outline" onClick={open}>
                {t('actions.newToken')}
              </Button>
            )}
            title={t('newToken.title', name)}
            consequences={[t('newToken.consequence')]}
            confirmLabel={t('actions.newToken')}
            pending={issue.isPending}
            error={issue.error?.message ?? null}
            onOpenChange={() => {
              issue.reset()
            }}
            onConfirm={(close) => {
              issue.mutate(agent.id, {
                onSuccess: (next) => {
                  close()
                  setIssued(next)
                  issue.reset()
                },
              })
            }}
          />
        ) : null}
        {active || agent.status === 'suspended' ? (
          <Button
            size="sm"
            variant="outline"
            disabled={status.isPending}
            onClick={() => {
              status.mutate({
                id: agent.id,
                action: active ? 'suspend' : 'resume',
              })
            }}
          >
            {active ? t('actions.suspend') : t('actions.resume')}
          </Button>
        ) : null}
        {approved ? (
          <ConfirmAction
            trigger={(open) => (
              <Button size="sm" variant="outline" onClick={open}>
                {t('actions.removeProduction')}
              </Button>
            )}
            title={t('removeProduction.title', name)}
            consequences={[t('removeProduction.consequence')]}
            confirmLabel={t('actions.removeProduction')}
            pending={production.isPending}
            error={production.error?.message ?? null}
            onOpenChange={() => {
              production.reset()
            }}
            onConfirm={(close) => {
              production.mutate(
                { id: agent.id, approved: false },
                { onSuccess: close },
              )
            }}
          />
        ) : null}
        <ConfirmAction
          trigger={(open) => (
            <Button size="sm" variant="destructive" onClick={open}>
              {t('actions.revoke')}
            </Button>
          )}
          title={t('revoke.title', name)}
          consequences={[t('revoke.consequence0'), t('revoke.consequence1')]}
          confirmLabel={t('actions.revoke')}
          pending={status.isPending}
          error={status.error?.message ?? null}
          onOpenChange={() => {
            status.reset()
          }}
          onConfirm={(close) => {
            status.mutate(
              { id: agent.id, action: 'revoke' },
              { onSuccess: close },
            )
          }}
        />
      </div>
      {agent.status === 'suspended' ? (
        <p className="text-xs text-muted-foreground">{t('resumeNote')}</p>
      ) : null}
      {status.isError && status.variables.action !== 'revoke' ? (
        <Alert variant="destructive">
          <AlertDescription>{status.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <Dialog
        open={issued !== null}
        onOpenChange={(next) => {
          if (!next) setIssued(null)
        }}
      >
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
          <DialogHeader>
            <DialogTitle>{t('issued.title')}</DialogTitle>
            <DialogDescription>
              {t('issued.description', name)}
            </DialogDescription>
          </DialogHeader>
          {issued ? (
            <AgentIssuedToken
              issued={issued}
              cli={cli}
              apiURL={apiURL}
              onDone={() => {
                setIssued(null)
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  )
}

// ref: 5f2a5893e970
