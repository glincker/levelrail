import { Suspense, lazy, useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  EllipsisGlassIcon,
  LayersGlassIcon,
  LockGlassIcon,
  PauseGlassIcon,
  PlayGlassIcon,
  RotateCwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import {
  useComposeServiceAction,
  useComposeStack,
  useRedeployCompose,
  type ComposeServiceVerb,
} from '../queries/composeStack'
import type { ComposePhase, ComposeStackService } from '../types/compose'
import { formatAge } from '../lib/format'
import { ApiError } from '../lib/apiError'
import { ComposeLockNotice } from './ComposeLockNotice'
import { ComposeEditDialog } from './ComposeEditDialog'
import {
  ComposeRollbackDialog,
  ComposeDownDialog,
  ComposeStopServiceDialog,
} from './ComposeStackDialogs'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { DataTableCard } from '@/components/ui/data-table-card'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { useDomainUrl } from './overview/useAppUrl'

const ComposeServiceShell = lazy(() =>
  import('./ComposeServiceShell').then((m) => ({
    default: m.ComposeServiceShell,
  })),
)

const ReconfigureDialog = lazy(() =>
  import('./templates/ReconfigureDialog').then((m) => ({
    default: m.ReconfigureDialog,
  })),
)

const ComposeChoicesDialog = lazy(() =>
  import('./ComposeChoicesDialog').then((m) => ({
    default: m.ComposeChoicesDialog,
  })),
)
const ComposeMoveDialog = lazy(() =>
  import('./ComposeMoveDialog').then((m) => ({
    default: m.ComposeMoveDialog,
  })),
)

const ComposeCloneDialog = lazy(() =>
  import('./ComposeCloneDialog').then((m) => ({
    default: m.ComposeCloneDialog,
  })),
)

const ComposeServiceSettings = lazy(() =>
  import('./ComposeServiceSettings').then((m) => ({
    default: m.ComposeServiceSettings,
  })),
)

const ComposeUpdatesCard = lazy(() =>
  import('./ComposeUpdatesCard').then((m) => ({
    default: m.ComposeUpdatesCard,
  })),
)

const ComposeSchedulesCard = lazy(() =>
  import('./ComposeSchedulesCard').then((m) => ({
    default: m.ComposeSchedulesCard,
  })),
)

type BadgeVariant = 'success' | 'warning' | 'destructive' | 'muted' | 'info'

const PHASE_VARIANT: Record<ComposePhase, BadgeVariant> = {
  running: 'success',
  progressing: 'info',
  degraded: 'warning',
  failed: 'destructive',
  stopped: 'muted',
}

const READY_VARIANT: Record<ComposeStackService['ready'], BadgeVariant> = {
  True: 'success',
  False: 'destructive',
  Unknown: 'info',
}

// Renders only for apps deployed from a compose file; any other app's
// stack lookup is a 404 and the panel stays out of the way.
export function ComposeStackPanel({ appId }: { appId?: string }) {
  const { t } = useTranslation('compose')
  const stack = useComposeStack(appId)
  const redeploy = useRedeployCompose(appId ?? '')
  const serviceAction = useComposeServiceAction(appId ?? '')
  const [stopping, setStopping] = useState<string | null>(null)
  const [shell, setShell] = useState<{
    member: string
    service: string
  } | null>(null)
  const toUrl = useDomainUrl()
  const columns = useMemo<ResponsiveColumn<ComposeStackService>[]>(
    () => [
      {
        id: 'service',
        primary: true,
        header: t('stack.columns.service'),
        cell: (svc) => (
          <div className="min-w-0">
            <Link
              to="/apps/$name/overview"
              params={{ name: svc.name }}
              className="font-medium hover:underline"
            >
              {svc.key}
            </Link>
            {svc.domains?.map((domain) => (
              <a
                key={domain}
                href={toUrl(domain)}
                target="_blank"
                rel="noreferrer"
                className="block text-xs break-all text-muted-foreground hover:underline"
              >
                {domain}
              </a>
            ))}
          </div>
        ),
      },
      {
        id: 'status',
        header: t('stack.columns.status'),
        cell: (svc) => (
          <div className="min-w-0">
            <span className="flex flex-wrap items-center gap-1">
              <Badge variant={READY_VARIANT[svc.ready]}>
                {t(`stack.ready.${svc.ready}`)}
              </Badge>
              {svc.protected ? (
                <Badge variant="warning">
                  <LockGlassIcon size="1.2em" aria-hidden="true" />
                  {t('locked.badge')}
                </Badge>
              ) : null}
            </span>
            {svc.reason ? (
              <p className="mt-1 truncate text-xs text-muted-foreground">
                <ClipReveal text={svc.message} />
                {svc.reason}
                {svc.message ? `: ${svc.message}` : ''}
              </p>
            ) : null}
          </div>
        ),
      },
      {
        id: 'image',
        header: t('stack.columns.image'),
        priority: 2,
        cell: (svc) => (
          <TruncatedText
            as="span"
            text={svc.image}
            className="block truncate font-mono text-xs text-muted-foreground"
          />
        ),
      },
      {
        id: 'dependsOn',
        header: t('stack.columns.dependsOn'),
        priority: 3,
        cell: (svc) => (
          <span className="text-xs text-muted-foreground">
            {svc.depends_on && svc.depends_on.length > 0
              ? svc.depends_on
                  .map((d) =>
                    svc.depends_on_healthy?.includes(d)
                      ? t('stack.healthyDependency', { name: d })
                      : d,
                  )
                  .join(', ')
              : t('stack.noDependencies')}
          </span>
        ),
      },
    ],
    [t, toUrl],
  )

  if (!appId || stack.isPending) return null
  if (stack.isError) {
    if (stack.error instanceof ApiError && stack.error.status === 404)
      return null
    return (
      <Alert variant="destructive">
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
        <AlertDescription>
          {t('stack.loadFailed', { message: stack.error.message })}
        </AlertDescription>
      </Alert>
    )
  }

  const data = stack.data
  const anyLocked = data.services.some((s) => s.protected)
  const unhealthy = data.services.filter(
    (s) => s.ready === 'False' && !s.suspended,
  )
  const runRedeploy = (service?: string) => {
    redeploy.mutate(service, {
      onSuccess: (res) =>
        toast.add({
          title: t('stack.redeployStarted', {
            services: res.restarted.join(', '),
          }),
          type: 'success',
        }),
      onError: (err) => toast.add({ title: err.message, type: 'error' }),
    })
  }

  const runAction = (service: string, verb: ComposeServiceVerb) => {
    const done = {
      start: 'serviceActions.started',
      stop: 'serviceActions.stopped',
      restart: 'serviceActions.restarted',
    } as const
    serviceAction.mutate(
      { service, verb },
      {
        onSuccess: () =>
          toast.add({ title: t(done[verb], { service }), type: 'success' }),
        onError: (err) => toast.add({ title: err.message, type: 'error' }),
      },
    )
  }

  const restartUnhealthy = () => {
    for (const svc of unhealthy) runAction(svc.key, 'restart')
  }

  return (
    <>
      <DataTableCard
        title={
          <span className="flex items-center gap-2">
            <LayersGlassIcon className="size-5" aria-hidden="true" />
            {t('stack.title')}
          </span>
        }
        chip={
          <span className="flex flex-wrap items-center gap-2">
            <Badge variant={PHASE_VARIANT[data.phase]}>
              {t(`stack.phase.${data.phase}`)}
            </Badge>
            {data.revision ? (
              <Badge variant="outline">
                {t('stack.revision', { revision: data.revision })}
              </Badge>
            ) : null}
          </span>
        }
        description={
          <>
            {t('stack.description', { count: data.services.length })}
            {data.deployed_at
              ? ` ${t('stack.deployedAt', { when: formatAge(data.deployed_at) })}`
              : null}
            {data.template_id
              ? `, ${t('stack.fromTemplate', { id: data.template_id })}`
              : null}
          </>
        }
      >
        <div className="flex flex-wrap gap-2 border-b border-border p-(--glinr-card-pad)">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={redeploy.isPending || anyLocked}
            onClick={() => {
              runRedeploy()
            }}
          >
            <RotateCwGlassIcon size="1.4em" />
            {t('stack.redeployAll')}
          </Button>
          {unhealthy.length > 0 ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={serviceAction.isPending}
              onClick={restartUnhealthy}
            >
              <RotateCwGlassIcon size="1.4em" />
              {t('stack.restartUnhealthy', { n: unhealthy.length })}
            </Button>
          ) : null}
          <ComposeEditDialog
            appId={data.app_id}
            currentRevision={data.revision}
            services={data.services}
          />
          <ComposeRollbackDialog
            appId={data.app_id}
            currentRevision={data.revision}
            services={data.services}
          />
          <Suspense fallback={null}>
            <ComposeChoicesDialog appId={data.app_id} />
            <ComposeCloneDialog appId={data.app_id} />
            <ComposeMoveDialog appId={data.app_id} />
            {data.template_id ? (
              <ReconfigureDialog appId={data.app_id} />
            ) : null}
          </Suspense>
          <ComposeDownDialog appId={data.app_id} services={data.services} />
        </div>
        {anyLocked ? (
          <div className="border-b border-border p-(--glinr-card-pad)">
            <ComposeLockNotice services={data.services} />
          </div>
        ) : null}
        <ResponsiveTable
          flush
          rows={data.services}
          columns={columns}
          getRowId={(svc) => svc.name}
          ariaLabel={t('stack.tableLabel')}
          renderActions={(svc) => (
            <div className="flex justify-end gap-1">
              <Button
                type="button"
                size="sm"
                variant="ghost"
                render={
                  <Link to="/apps/$name/logs" params={{ name: svc.name }} />
                }
                nativeButton={false}
              >
                {t('stack.logs')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                aria-label={t('stack.redeployServiceLabel', {
                  service: svc.key,
                })}
                disabled={redeploy.isPending || svc.protected}
                onClick={() => {
                  runRedeploy(svc.key)
                }}
              >
                {t('stack.redeployService')}
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t('serviceActions.menu', {
                        service: svc.key,
                      })}
                    />
                  }
                >
                  <EllipsisGlassIcon size="1.4em" />
                </DropdownMenuTrigger>
                <DropdownMenuContent>
                  <DropdownMenuItem
                    onClick={() => {
                      setShell({ member: svc.name, service: svc.key })
                    }}
                  >
                    <PlayGlassIcon size="1.4em" />
                    {t('serviceActions.shell')}
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    onClick={() => {
                      runAction(svc.key, 'restart')
                    }}
                  >
                    <RotateCwGlassIcon size="1.4em" />
                    {t('serviceActions.restart')}
                  </DropdownMenuItem>
                  {svc.suspended ? (
                    <DropdownMenuItem
                      onClick={() => {
                        runAction(svc.key, 'start')
                      }}
                    >
                      <PlayGlassIcon size="1.4em" />
                      {t('serviceActions.start')}
                    </DropdownMenuItem>
                  ) : (
                    <DropdownMenuItem
                      onClick={() => {
                        setStopping(svc.key)
                      }}
                    >
                      <PauseGlassIcon size="1.4em" />
                      {t('serviceActions.stop')}
                    </DropdownMenuItem>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          )}
        />
      </DataTableCard>
      {shell ? (
        <Suspense fallback={null}>
          <ComposeServiceShell
            member={shell.member}
            service={shell.service}
            onClose={() => setShell(null)}
          />
        </Suspense>
      ) : null}
      <ComposeStopServiceDialog
        service={stopping}
        dependents={data.services
          .filter((s) => s.depends_on?.includes(stopping ?? ''))
          .map((s) => s.key)}
        onOpenChange={(open) => {
          if (!open) setStopping(null)
        }}
        onConfirm={() => {
          if (stopping) runAction(stopping, 'stop')
          setStopping(null)
        }}
      />
      <Suspense fallback={null}>
        <ComposeServiceSettings appId={data.app_id} />
        <ComposeUpdatesCard appId={data.app_id} />
        <ComposeSchedulesCard appId={data.app_id} />
      </Suspense>
    </>
  )
}
