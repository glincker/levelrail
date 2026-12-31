import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import {
  applyTriggerDeployResult,
  isPendingApproval,
  nodeWaitOf,
  triggerDeploy,
} from '../../queries/deploys'
import { useRegistryCredentialUsage } from '../../queries/registryVendors'
import {
  buildRedeployPlan,
  stillAsPlanned,
  type PlannedRedeploy,
} from './redeployPlan'

type Outcome =
  | { kind: 'started' | 'approval' | 'waiting' | 'changed' }
  | { kind: 'failed'; message: string }

export function RedeployAfterLogin({
  credentialId,
  open,
  onOpenChange,
}: {
  credentialId: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="sm">
      {open ? (
        <RedeployList
          credentialId={credentialId}
          onClose={() => onOpenChange(false)}
        />
      ) : null}
    </ModalShell>
  )
}

function AppLink({ app }: { app: string }) {
  return (
    <Link
      to="/apps/$name"
      params={{ name: app }}
      className="font-mono underline underline-offset-2 hover:text-primary"
    >
      {app}
    </Link>
  )
}

function RedeployList({
  credentialId,
  onClose,
}: {
  credentialId: string
  onClose: () => void
}) {
  const { t } = useTranslation('registryCredentials')
  const queryClient = useQueryClient()
  const usage = useRegistryCredentialUsage(credentialId)
  const apps = usage.data?.services
  const plan = useQuery({
    queryKey: ['registry-credentials', 'redeploy-plan', credentialId, apps],
    queryFn: () => buildRedeployPlan(apps ?? []),
    enabled: apps !== undefined,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const [started, setStarted] = useState(false)
  const [outcomes, setOutcomes] = useState<Record<string, Outcome>>({})

  // No confirm flag: a protected environment refuses here as it does elsewhere.
  async function redeployOne(p: PlannedRedeploy): Promise<Outcome> {
    try {
      if (!(await stillAsPlanned(p))) return { kind: 'changed' }
      const result = await triggerDeploy(p.app, {
        image: p.image,
        queueWhileOffline: true,
      })
      applyTriggerDeployResult(queryClient, p.app, result)
      if (isPendingApproval(result)) return { kind: 'approval' }
      return { kind: nodeWaitOf(result) ? 'waiting' : 'started' }
    } catch (err) {
      return {
        kind: 'failed',
        message: err instanceof Error ? err.message : String(err),
      }
    }
  }

  async function redeployAll(planned: PlannedRedeploy[]) {
    setStarted(true)
    for (const p of planned) {
      const outcome = await redeployOne(p)
      setOutcomes((prev) => ({ ...prev, [p.app]: outcome }))
    }
  }

  const error = usage.error ?? plan.error
  const redeploy = plan.data?.redeploy ?? []
  const listed = plan.data?.listed ?? []

  return (
    <>
      <ModalHeader>
        <DialogTitle>{t('redeploy.title')}</DialogTitle>
        <DialogDescription>{t('redeploy.description')}</DialogDescription>
      </ModalHeader>
      <div className="space-y-3 text-sm">
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        ) : !plan.data ? (
          <p className="text-muted-foreground">{t('redeploy.checking')}</p>
        ) : redeploy.length + listed.length === 0 ? (
          <p className="text-muted-foreground">{t('redeploy.none')}</p>
        ) : null}
        <ul className="space-y-1">
          {redeploy.map((p) => {
            const outcome = outcomes[p.app]
            return (
              <li key={p.app} className="break-all">
                <AppLink app={p.app} />
                <span className="text-muted-foreground"> {p.image}</span>
                {outcome ? (
                  <p role="status" className="text-xs">
                    {outcome.kind === 'failed'
                      ? outcome.message
                      : t(`redeploy.outcome.${outcome.kind}`)}
                  </p>
                ) : null}
              </li>
            )
          })}
          {listed.map((l) => (
            <li key={l.app} className="break-all">
              <AppLink app={l.app} />
              <p className="text-xs text-muted-foreground">
                {t(`redeploy.listed.${l.reason}`)}
              </p>
            </li>
          ))}
        </ul>
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('redeploy.close')}
        </Button>
        {redeploy.length > 0 ? (
          <Button
            type="button"
            writeAction
            disabled={started}
            onClick={() => void redeployAll(redeploy)}
          >
            {t('redeploy.run')}
          </Button>
        ) : null}
      </ModalFooter>
    </>
  )
}

// ref: 57efdbd16dc6
