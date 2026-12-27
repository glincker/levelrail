import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  ExternalLinkGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { handoffUrl, openAddress } from '../../lib/addressHandoff'
import {
  checkHostname,
  tunnelState,
  useAddressAnswers,
  useCloudflareTunnelSettings,
  useTunnelRoutes,
  type TunnelCheck,
} from '../../queries/cloudflareTunnel'
import {
  dashboardUrlQueryOptions,
  needsDashboardUrlConfirm,
  useUpdateDashboardUrl,
} from '../../queries/dashboardUrl'
import { recheckDomain, useDomainCheck } from '../../queries/domainCheck'
import {
  httpsStatusKey,
  httpsStatusQueryOptions,
} from '../../queries/httpsStatus'
import { useMintLoginLink } from '../../queries/loginLinks'
import { useSetOnboarding } from '../../queries/meOnboarding'
import { setupGuideKey } from '../../queries/setupGuide'
import { useDomainUrl } from '../overview/useAppUrl'
import { PasskeyResetConfirm } from '../passkeys/PasskeyResetConfirm'
import { DnsRecords } from './AppsDomainField'
import { useOnboardingFlow } from './onboardingContext'

const LINK_TTL_SECONDS =
  Number(import.meta.env.VITE_ONBOARDING_HANDOFF_TTL_SECONDS) || 300

type StageState = 'done' | 'busy' | 'failed' | 'waiting'
interface Stage {
  id: 'tunnel' | 'route' | 'dns' | 'certificate' | 'answers'
  state: StageState
}

const REASONS = [
  'dns_missing',
  'not_public',
  'unreachable',
  'no_route',
  'connector_down',
  'origin_unreachable',
] as const

/** Anything that answers without being this server counts as another one. */
const reasonOf = (check: TunnelCheck) =>
  REASONS.find((r) => r === check.result) ?? 'other_server'

function StageMark({ state }: { state: StageState }) {
  if (state === 'busy') return <LevelrailLoader size="row" decorative />
  if (state === 'done')
    return (
      <CircleCheckGlassIcon
        aria-hidden="true"
        className="size-5 text-tone-success"
      />
    )
  if (state === 'failed')
    return (
      <CircleAlertGlassIcon
        aria-hidden="true"
        className="size-5 text-tone-warning"
      />
    )
  return (
    <CircleMinusGlassIcon
      aria-hidden="true"
      className="size-5 text-muted-foreground"
    />
  )
}

function Stages({ stages }: { stages: readonly Stage[] }) {
  const { t } = useTranslation('onboarding')
  return (
    <ol aria-live="polite" className="grid gap-2 sm:grid-cols-3">
      {stages.map(({ id, state }) => (
        <li
          key={id}
          className="flex min-w-0 items-center gap-2 rounded-xl bg-foreground/4 px-3 py-2"
        >
          <span className="shrink-0">
            <StageMark state={state} />
          </span>
          <span className="min-w-0 text-sm">
            <span className="block font-medium">{t(`move.stage.${id}`)}</span>
            <span className="block text-muted-foreground">
              {t(`move.state.${state}`)}
            </span>
          </span>
        </li>
      ))}
    </ol>
  )
}

/** Shown at the new address: sign-in and links follow it only once someone says so. */
function Arrived({ origin }: { origin: string }) {
  const { t } = useTranslation('onboarding')
  const qc = useQueryClient()
  const saved = useQuery({ ...dashboardUrlQueryOptions(), retry: false })
  const update = useUpdateDashboardUrl()
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: setupGuideKey })
    void qc.invalidateQueries({ queryKey: httpsStatusKey })
  }
  if (saved.isPending) return null
  if (saved.data?.dashboard_url === origin)
    return (
      <p role="status" className="flex items-center gap-2 text-sm">
        <StageMark state="done" />
        {t('move.kept')}
      </p>
    )
  return (
    <div className="space-y-2">
      <p className="text-sm text-muted-foreground">{t('move.keepHint')}</p>
      <Button
        type="button"
        disabled={update.isPending}
        onClick={() =>
          update.mutate({ dashboard_url: origin }, { onSuccess: refresh })
        }
      >
        {t('move.keep')}
      </Button>
      {update.isError && !needsDashboardUrlConfirm(update.error) ? (
        <p role="alert" className="text-sm text-destructive">
          {update.error.message}
        </p>
      ) : null}
      <PasskeyResetConfirm update={update} onSaved={refresh} />
    </div>
  )
}

/** AddressMove follows a new address until it reaches this server, then takes setup there. */
export function AddressMove({
  origin,
  stages,
  fix,
  onRetry,
}: {
  origin: string
  stages: readonly Stage[]
  /** What to do about a stage that waits for the user. */
  fix?: ReactNode
  onRetry: () => void
}) {
  const { t } = useTranslation('onboarding')
  const { run } = useOnboardingFlow()
  const { hostname, host, port, protocol } = new URL(origin)
  const arrived = window.location.origin === origin
  // The check asks over https on 443, so any other address is never vouched for.
  const checkable = !arrived && protocol === 'https:' && port === ''
  const answers = useAddressAnswers(hostname, checkable)
  const progress = useSetOnboarding()
  const mint = useMintLoginLink()
  const [moving, setMoving] = useState(false)
  const [failed, setFailed] = useState<'save' | 'check' | 'link'>()

  if (arrived)
    return (
      <Panel title={t('move.arrived', { host })}>
        <Arrived origin={origin} />
      </Panel>
    )

  const ready = answers.data?.this_server === true
  const move = async () => {
    setFailed(undefined)
    setMoving(true)
    let stage: typeof failed = 'save'
    try {
      await progress.mutateAsync({
        state: 'in_progress',
        current_step: 'address',
      })
      // Asked again right before a sign-in link is made: DNS may have moved since.
      stage = 'check'
      const now = await checkHostname(hostname)
      if (!now.this_server) {
        setFailed('check')
        void answers.refetch()
        return
      }
      stage = 'link'
      const link = await mint.mutateAsync({
        ttl_seconds: LINK_TTL_SECONDS,
        move_session: true,
      })
      openAddress(handoffUrl(origin, run, link.url))
    } catch {
      setFailed(stage)
    } finally {
      setMoving(false)
    }
  }
  const answerState: StageState = ready
    ? 'done'
    : answers.isError
      ? 'failed'
      : checkable
        ? 'busy'
        : 'waiting'
  const all: Stage[] = [
    // An answer from this server proves everything before it, also behind a proxy.
    ...stages.map((s) => (ready ? { ...s, state: 'done' as const } : s)),
    { id: 'answers', state: answerState },
  ]
  return (
    <Panel title={t(ready ? 'move.ready' : 'move.title', { host })}>
      <Stages stages={all} />
      {ready ? null : (
        <div className="space-y-2 text-sm text-muted-foreground">
          {fix}
          {answers.isError ? (
            <p role="alert" className="text-destructive">
              {answers.error.message}
            </p>
          ) : answers.data ? (
            <p>{t(`move.reason.${reasonOf(answers.data)}`)}</p>
          ) : null}
        </div>
      )}
      {failed ? (
        <p role="alert" className="text-sm text-destructive">
          {t(`move.failed.${failed}`)}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        {ready ? (
          <Button type="button" disabled={moving} onClick={() => void move()}>
            {t(moving ? 'move.moving' : 'move.go')}
          </Button>
        ) : (
          <Button
            type="button"
            variant="outline"
            disabled={answers.isFetching}
            onClick={() => {
              onRetry()
              if (checkable) void answers.refetch()
            }}
          >
            {t('move.retry')}
          </Button>
        )}
        {!ready || failed === 'link' ? (
          <Button
            variant="ghost"
            nativeButton={false}
            render={
              <a
                href={handoffUrl(origin, run)}
                target="_blank"
                rel="noreferrer"
              />
            }
          >
            {t('move.open')}
            <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        ) : null}
      </div>
      <p className="text-sm text-muted-foreground">
        {t(ready ? 'move.signInNote' : 'move.stay')}
      </p>
    </Panel>
  )
}

function Panel({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section
      aria-label={title}
      className="space-y-3 rounded-2xl bg-card p-4 ring-1 ring-border"
    >
      <h3 className="text-base font-medium wrap-anywhere">{title}</h3>
      {children}
    </section>
  )
}

/** The dashboard's own name: DNS, certificate, answer. */
export function DomainMove({ domain }: { domain: string }) {
  const queryClient = useQueryClient()
  const { t } = useTranslation('onboarding')
  const { t: th } = useTranslation('https')
  const toUrl = useDomainUrl()
  const https = useQuery({ ...httpsStatusQueryOptions(), retry: false })
  const dns = useDomainCheck('', domain)
  const points =
    dns.data?.status === 'connected' || dns.data?.status === 'propagating'
  const cert = https.data?.state
  const certFailed = cert === 'failed'
  const stages: Stage[] = [
    {
      id: 'dns',
      state: points ? 'done' : dns.isError ? 'failed' : 'busy',
    },
    {
      id: 'certificate',
      state:
        cert === 'issued'
          ? 'done'
          : certFailed
            ? 'failed'
            : cert === 'pending'
              ? 'busy'
              : 'waiting',
    },
  ]
  return (
    <AddressMove
      origin={new URL(toUrl(domain)).origin}
      stages={stages}
      onRetry={() => {
        void recheckDomain(queryClient, '', domain)
        void https.refetch()
      }}
      fix={
        <>
          {dns.isError ? <p>{t('appsDomain.checkFailed')}</p> : null}
          {dns.data && !points ? (
            <>
              <p>{t('move.addRecord')}</p>
              <DnsRecords name={domain} />
            </>
          ) : null}
          {certFailed ? (
            <p>{th(`hint.${https.data?.hint ?? 'unknown'}`)}</p>
          ) : null}
        </>
      }
    />
  )
}

/** The hostname Cloudflare sends to the dashboard: connector, route, answer. */
export function TunnelMove() {
  const { t } = useTranslation('onboarding')
  const { data: settings } = useCloudflareTunnelSettings()
  const routes = useTunnelRoutes(settings.enabled)
  if (!settings.enabled) return null
  const list = routes.data?.routes ?? []
  // Any other route leads to an app, which must never be sent a sign-in link.
  const route = list.find(
    (r) => !r.path && r.service === settings.services?.dashboard,
  )
  const state = tunnelState(settings)
  const tunnel: Stage = {
    id: 'tunnel',
    state:
      state === 'connected' || state === 'degraded'
        ? 'done'
        : state === 'error'
          ? 'failed'
          : 'busy',
  }
  if (!route)
    return (
      <Panel title={t('move.titleTunnel')}>
        <Stages
          stages={[
            tunnel,
            {
              id: 'route',
              state: tunnel.state === 'done' ? 'busy' : 'waiting',
            },
            { id: 'answers', state: 'waiting' },
          ]}
        />
        {tunnel.state === 'done' ? (
          <p className="text-sm text-muted-foreground">
            {t(list.length > 0 ? 'move.pickRoute' : 'move.addRoute')}
          </p>
        ) : null}
        <p className="text-sm text-muted-foreground">{t('move.stay')}</p>
      </Panel>
    )
  return (
    <AddressMove
      key={route.hostname}
      origin={`https://${route.hostname}`}
      stages={[tunnel, { id: 'route', state: 'done' }]}
      onRetry={() => void routes.refetch()}
    />
  )
}

// ref: 19af65e1c8e2
