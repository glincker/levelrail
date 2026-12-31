import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { RocketGlassIcon, UndoGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { useQuery } from '@tanstack/react-query'
import { projectTopologyQueryOptions } from '../../queries/projectTopology'
import { InfraCanvas } from '../topology/InfraCanvas'
import type { ProjectTopologyGraph } from '../../types/projectTopology'
import {
  useProjectRun,
  useProjectServices,
  type ProjectRunAction,
  type ProjectRunResponse,
  type ProjectServices,
} from '../../queries/projectServices'

// A step error can be "status 409: {json body}"; show the server's own sentence.
function stepReason(error: string): string {
  const body = /status \d+: (\{.*\})/s.exec(error)?.[1]
  if (!body) return error
  try {
    const parsed = JSON.parse(body) as { error?: unknown }
    return typeof parsed.error === 'string' ? parsed.error : error
  } catch {
    return error
  }
}

// Maps the services payload onto the canvas graph so health colours come for free.
function toGraph(
  s: ProjectServices,
  topology?: ProjectTopologyGraph,
): ProjectTopologyGraph {
  // Only the topology payload carries the chosen icon and image for card logos.
  const facts = new Map(
    topology?.nodes.map((n) => [`${n.kind}:${n.label}`, n.facts]),
  )
  return {
    nodes: (s.nodes ?? []).map((n) => ({
      id: n.ref,
      kind: n.kind,
      label: n.name,
      status: n.health,
      facts: facts.get(`${n.kind}:${n.name}`),
    })),
    edges: (s.edges ?? []).map((e) => ({
      from: e.from,
      to: e.to,
      kind: 'depends_on' as const,
    })),
  }
}

export function ProjectServicesPanel({
  projectId,
}: Readonly<{ projectId: string }>) {
  const t = useUntypedNamespaceT('projectServices')
  const services = useProjectServices(projectId)
  const run = useProjectRun(projectId)
  const topology = useQuery(projectTopologyQueryOptions(projectId))
  const [action, setAction] = useState<ProjectRunAction | null>(null)
  const [plan, setPlan] = useState<ProjectRunResponse | null>(null)
  const [outcome, setOutcome] = useState<ProjectRunResponse | null>(null)
  const [error, setError] = useState<string | null>(null)

  const nodes = services.data?.nodes ?? []
  if (services.isSuccess && nodes.length === 0) return null

  const close = () => {
    setAction(null)
    setPlan(null)
    setError(null)
  }
  const start = (next: ProjectRunAction) => {
    setAction(next)
    setPlan(null)
    setOutcome(null)
    setError(null)
    run.mutate(
      { action: next, apply: false },
      {
        onSuccess: setPlan,
        onError: (e) => setError(e.message),
      },
    )
  }
  const confirm = () => {
    if (!action) return
    run.mutate(
      { action, apply: true },
      {
        onSuccess: (res) => {
          setOutcome(res)
          close()
        },
        onError: (e) => setError(e.message),
      },
    )
  }

  const steps = plan?.plan ?? []
  const result = outcome?.result
  const failures = (result?.steps ?? []).filter((s) => s.error)
  return (
    <Card size="sm">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <CardTitle className="text-sm">{t('title')}</CardTitle>
        <div className="flex items-center gap-2">
          <Button size="sm" onClick={() => start('deploy')}>
            <RocketGlassIcon className="size-4" />
            {t('deployAll')}
          </Button>
          <Button size="sm" variant="outline" onClick={() => start('rollback')}>
            <UndoGlassIcon className="size-4" />
            {t('rollbackAll')}
          </Button>
        </div>
      </CardHeader>
      <CardContent className="space-y-2">
        {services.isError ? (
          <LoadError
            title={t('loadFailed')}
            error={services.error}
            onRetry={() => void services.refetch()}
          />
        ) : null}
        {result ? (
          <Alert
            variant={result.ok ? 'default' : 'destructive'}
            data-testid="services-result"
          >
            <AlertDescription>
              {result.ok
                ? t('resultOk', { count: result.steps?.length ?? 0 })
                : t('resultFailed', { name: result.failed ?? '' })}
              {result.rolled_back?.length
                ? ` ${t('resultRolledBack', { list: result.rolled_back.join(', ') })}`
                : ''}
              {failures.length > 0 ? (
                <ul className="mt-1 space-y-0.5 break-words">
                  {failures.map((s) => (
                    <li key={`${s.ref}-${s.status}`}>
                      <span className="font-medium">
                        {s.ref.slice(s.ref.indexOf('/') + 1)}
                      </span>
                      : {stepReason(s.error ?? '')}
                    </li>
                  ))}
                </ul>
              ) : null}
              {failures.some((s) => s.error?.includes('deploy approval')) ? (
                <Link to="/approvals" className="underline">
                  {t('reviewApproval')}
                </Link>
              ) : null}
            </AlertDescription>
          </Alert>
        ) : null}
        {services.data ? (
          <InfraCanvas
            projectId={projectId}
            graph={toGraph(services.data, topology.data)}
          />
        ) : null}
      </CardContent>
      <ConfirmDialog
        open={action !== null}
        onOpenChange={(o) => {
          if (!o) close()
        }}
        title={t(action === 'rollback' ? 'rollbackTitle' : 'deployTitle')}
        description={t('planHint')}
        confirmLabel={t(action === 'rollback' ? 'rollbackAll' : 'deployAll')}
        pendingLabel={t('applying')}
        pending={run.isPending && plan !== null}
        confirmDisabled={plan === null}
        tone={action === 'rollback' ? 'destructive' : 'default'}
        error={error}
        onConfirm={confirm}
      >
        {plan === null && !error ? (
          <p className="text-sm text-muted-foreground">{t('planLoading')}</p>
        ) : (
          <ol className="space-y-1 text-sm" aria-label={t('planLabel')}>
            {steps.map((s) => (
              <li key={s.ref} className="flex items-center gap-2">
                <span className="w-5 text-muted-foreground tabular-nums">
                  {s.level + 1}
                </span>
                <span className="font-medium">{s.name}</span>
                <span className="text-xs text-muted-foreground">
                  {t(`kind.${s.kind}`, { defaultValue: s.kind })} ·{' '}
                  {t(`step.${s.action}`, { defaultValue: s.action })}
                </span>
              </li>
            ))}
          </ol>
        )}
      </ConfirmDialog>
    </Card>
  )
}

// ref: eb84a89411d6
