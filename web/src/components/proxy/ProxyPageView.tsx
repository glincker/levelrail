// The Network > Proxy page: one scrolling page to run the proxy from.
import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { type BrandIconName } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useRegisterPageTitle } from '@/components/shell/pageTitleStore'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useOptionalCertificates } from '../../queries/certificates'
import { useNetworkProxy } from '../../queries/networkProxy'
import {
  useProxyIntegration,
  type ProxyProviderKind,
} from '../../queries/proxyIntegration'
import { useStandaloneDomains } from '../../queries/standaloneDomains'
import { ProblemsSection } from './ProblemsSection'
import { ProviderMark } from './ProviderMark'
import { ProxyInFront } from './ProxyInFront'
import { FALLBACK_PROVIDERS } from './proxyProviders'
import {
  buildRoutes,
  buildTargets,
  needsAttention,
  type RouteRow,
} from './proxyModel'
import { RecentRequests } from './RecentRequests'
import type { RouteAction, RouteActionKind } from './routeActions'
import { RoutesSection } from './RoutesSection'
import { ProxyScene } from './scene/ProxyScene'
import { TraceBar, TraceResult } from './TraceRequest'
import { useTrace } from './useTrace'
import { ClipReveal } from '@/components/ui/ClipReveal'

const RouteDialogs = lazy(() => import('./RouteDialogs'))
const AddRouteModal = lazy(() => import('./AddRouteModal'))

const scrollTo = (id: string) =>
  document.getElementById(id)?.scrollIntoView?.({ block: 'nearest' })

export function ProxyPageView() {
  const { t } = useTranslation('proxyPage')
  const { t: tp } = useTranslation('domainProxy')
  useRegisterPageTitle(t('title'))
  const isRoot = useIsRoot()
  const network = useNetworkProxy()
  const integration = useProxyIntegration()
  const standalone = useStandaloneDomains()
  const certificates = useOptionalCertificates()
  const [action, setAction] = useState<RouteAction | null>(null)
  const [adding, setAdding] = useState(false)
  const [logHost, setLogHost] = useState('')
  const [setup, setSetup] = useState<ProxyProviderKind | null>(null)
  // Older servers lack these reads; the page then shows what it has.
  const data = integration.data ?? null
  const records = Array.isArray(standalone.data) ? standalone.data : []
  const rows = buildRoutes(network.data.domains, data?.domains ?? [], records)
  const targets = buildTargets(rows)
  const traceState = useTrace(rows)
  const provider = data?.provider ?? 'embedded'
  const fronted = provider !== 'embedded'
  const proxy: BrandIconName | null =
    provider === 'haproxy' ? null : provider === 'embedded' ? 'caddy' : provider
  const proxyName = t(`provider.${provider}`)
  const problems = rows.filter(needsAttention)
  const act = (kind: RouteActionKind, row: RouteRow) => setAction({ kind, row })

  const examples = [...rows]
    .sort(
      (a, b) => Number(a.health === 'problem') - Number(b.health === 'problem'),
    )
    .filter((r) => !r.domain.startsWith('*'))
    .slice(0, 4)
    .map((r) => r.domain)
  const empty = rows.length === 0

  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <div>
        <header className="rounded-2xl bg-linear-to-br from-primary/10 via-card to-card p-3 shadow-sm">
          <div className="grid items-center gap-3 lg:grid-cols-[minmax(0,5fr)_minmax(0,4fr)]">
            <div className="min-w-0 space-y-2.5">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <h1 className="text-2xl font-semibold tracking-tight">
                  {t('title')}
                </h1>
                {empty ? (
                  <p className="text-sm text-muted-foreground">
                    {t('hero.nothing')}
                  </p>
                ) : (
                  <dl className="flex flex-wrap gap-1.5">
                    <Stat label={t('stats.domains')} value={rows.length} />
                    <Stat label={t('stats.targets')} value={targets.length} />
                    <Stat
                      label={t('stats.problems')}
                      value={problems.length}
                      bad={problems.length > 0}
                    />
                  </dl>
                )}
                <div className="ml-auto flex flex-wrap gap-2">
                  <Button size="sm" onClick={() => setAdding(true)}>
                    {t('routes.add')}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    render={<Link to="/domains" search={{ add: 1 }} />}
                  >
                    {t('actions.domain.title')}
                  </Button>
                </div>
              </div>
              <div className="flex w-fit max-w-full items-center gap-2 rounded-lg bg-background/70 py-1 pr-1 pl-1.5">
                <ProviderMark kind={provider} className="size-7" />
                <span className="truncate text-sm font-medium">
                  <ClipReveal text={proxyName} />
                  {proxyName}
                </span>
                {data ? (
                  <DropdownMenu>
                    <DropdownMenuTrigger
                      render={<Button size="sm" variant="ghost" />}
                    >
                      {t('inFront.change')}
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="start">
                      {(data.providers ?? FALLBACK_PROVIDERS).map((p) => (
                        <DropdownMenuItem
                          key={p.kind}
                          onClick={() => setSetup(p.kind)}
                        >
                          <ProviderMark kind={p.kind} className="size-6" />
                          {tp(`proxyPicker.provider.${p.kind}`)}
                        </DropdownMenuItem>
                      ))}
                    </DropdownMenuContent>
                  </DropdownMenu>
                ) : null}
              </div>
              <TraceBar state={traceState} examples={examples} />
            </div>
            {/* The slot sets the size; the pause control docks in a corner and
                shows on hover or focus where there is a pointer. */}
            <div className="h-56 min-w-0 [&_figure]:flex [&_figure]:h-full [&_figure]:flex-col [&_figure>div]:aspect-auto [&_figure>div]:min-h-0 [&_figure>div]:flex-1 [&_figure>div>div:last-child]:top-auto [&_figure>div>div:last-child]:bottom-0 [@media(hover:hover)]:[&:not(:hover):not(:focus-within)_figure>div>div:last-child_button]:opacity-0">
              <ProxyScene
                targets={targets}
                proxy={proxy}
                proxyName={proxyName}
                activeId={traceState.destination?.id ?? ''}
                tracing={traceState.destination !== null}
              />
            </div>
          </div>
        </header>
        <TraceResult state={traceState} />
      </div>

      <ProxyInFront
        data={data}
        pending={integration.isPending}
        failed={integration.isError}
        checking={integration.isFetching}
        refetch={integration.refetch}
        restartPolling={integration.restartPolling}
        opened={setup}
        onOpen={setSetup}
        onClose={() => setSetup(null)}
        onAddDomain={() => setAdding(true)}
      />

      {empty ? (
        <SetupSteps />
      ) : (
        <div className="grid min-w-0 items-start gap-(--glinr-page-gap) min-[1360px]:grid-cols-[minmax(0,1fr)_20rem] min-[1360px]:grid-rows-[auto_1fr]">
          <div className="min-w-0 min-[1360px]:col-start-2 min-[1360px]:row-start-1">
            <ProblemsSection
              rows={rows}
              fronted={fronted}
              isRoot={isRoot}
              onAction={act}
            />
          </div>
          <div className="min-w-0 min-[1360px]:col-start-1 min-[1360px]:row-span-2 min-[1360px]:row-start-1">
            <RoutesSection
              rows={rows}
              certificates={
                Array.isArray(certificates.data) ? certificates.data : []
              }
              fronted={fronted}
              isRoot={isRoot}
              onAction={act}
              onAdd={() => setAdding(true)}
              onTest={(row) => {
                traceState.run(row.domain, '/', 'GET')
                scrollTo('proxy-trace')
              }}
              onLogs={(row) => {
                setLogHost(row.domain.startsWith('*') ? '' : row.domain)
                scrollTo('proxy-logs')
              }}
            />
          </div>
          <div
            id="proxy-logs"
            className="min-w-0 min-[1360px]:col-start-2 min-[1360px]:row-start-2"
          >
            <RecentRequests rows={rows} host={logHost} onHost={setLogHost} />
          </div>
        </div>
      )}
      <Suspense fallback={null}>
        {action ? (
          <RouteDialogs
            key={`${action.kind}:${action.row.domain}`}
            action={action}
            rows={rows}
            standalone={records}
            fronted={fronted}
            onClose={() => setAction(null)}
          />
        ) : null}
        {adding ? <AddRouteModal onClose={() => setAdding(false)} /> : null}
      </Suspense>
    </div>
  )
}

const STEPS = [
  { id: 'domain', tone: 'bg-sky-500/15 text-sky-700 dark:text-sky-300' },
  { id: 'dns', tone: 'bg-violet-500/15 text-violet-700 dark:text-violet-300' },
  {
    id: 'trace',
    tone: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
  },
] as const

// First run: the order that gets a hostname serving traffic.
function SetupSteps() {
  const { t } = useTranslation('proxyPage')
  return (
    <section className="rounded-xl bg-card p-4 shadow-sm">
      <h2 className="text-base font-semibold">{t('steps.label')}</h2>
      <ol className="mt-3 grid gap-3 md:grid-cols-3">
        {STEPS.map((step, i) => (
          <li key={step.id} className="flex items-start gap-3">
            <span
              aria-hidden="true"
              className={`grid size-7 shrink-0 place-items-center rounded-full text-sm font-semibold ${step.tone}`}
            >
              {i + 1}
            </span>
            <span>
              <span className="block text-sm font-medium">
                {t(`steps.${step.id}.title`)}
              </span>
              <span className="block text-xs text-muted-foreground">
                {t(`steps.${step.id}.text`)}
              </span>
            </span>
          </li>
        ))}
      </ol>
    </section>
  )
}

function Stat({
  label,
  value,
  bad,
}: {
  label: string
  value: number
  bad?: boolean
}) {
  return (
    <div className="flex flex-row-reverse items-baseline gap-1.5 rounded-lg bg-background/70 px-2 py-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd
        className={
          bad
            ? 'text-sm font-semibold text-tone-danger tabular-nums'
            : 'text-sm font-semibold tabular-nums'
        }
      >
        {value}
      </dd>
    </div>
  )
}

// ref: d44282caf794
