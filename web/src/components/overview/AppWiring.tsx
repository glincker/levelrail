import { TruncatedText } from '@/components/ui/TruncatedText'
import { useDomainUrl } from './useAppUrl'
import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ContainerRegistryGlassIcon,
  DatabaseGlassIcon,
  PlusGlassIcon,
  ServerGlassIcon,
  WaypointsGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '../../lib/apiError'
import { useOptionalCertificates } from '../../queries/certificates'
import { useGitSource } from '../../queries/gitSources'
import type { AppDetail } from '../../types/appDetail'
import type { ReconcileCondition } from '../../types/deploy'
import type { DeployAttempt } from '../../types/deployAttempt'
import {
  DOT,
  TLS_DOT,
  tlsTone,
  worstTone,
  type WireTone,
} from '../pages/tlsDot'
import {
  CenterWires,
  EmptyRow,
  Group,
  ToneChip,
  WIRING_COLUMN,
  WIRING_GRID,
  WireItem,
} from '../pages/wiringKit'
import { linkedDatabases, registryHost } from './wiringModel'
import { deriveHeroStatus } from './heroStatus'
import { useAppAsleep } from '../../queries/appSleep'

/** Domains listed inline before the rest collapse into a +N. */
const SHOWN_DOMAINS = 3

type AppTab =
  '/apps/$name/domains' | '/apps/$name/volumes' | '/apps/$name/environment'

function EmptyLink({
  text,
  action,
  to,
  name,
}: Readonly<{ text: string; action: string; to: AppTab; name: string }>) {
  return (
    <EmptyRow
      text={text}
      action={action}
      actionNode={
        <Link
          to={to}
          params={{ name }}
          aria-label={action}
          title={action}
          className={buttonVariants({ variant: 'outline', size: 'icon-xs' })}
        >
          <PlusGlassIcon aria-hidden="true" />
        </Link>
      }
    />
  )
}

/** Group open state is remembered per app. */
function key(name: string, group: string): string {
  return `lr.wiring.app.${name}.${group}`
}

function Domains({ app }: Readonly<{ app: AppDetail }>) {
  const { t } = useTranslation('appOverview')
  const certs = useOptionalCertificates().data ?? []
  const domains = app.domains ?? []
  const toUrl = useDomainUrl()
  const tones = domains.map((d) =>
    tlsTone(certs.find((c) => c.domain === d)?.status),
  )
  return (
    <Group
      title={t('wiring.domains')}
      count={domains.length}
      tone={worstTone(tones)}
      storageKey={key(app.name, 'domains')}
    >
      {domains.length === 0 ? (
        <EmptyLink
          text={t('wiring.noDomains')}
          action={t('wiring.addDomain')}
          to="/apps/$name/domains"
          name={app.name}
        />
      ) : (
        <ul className="space-y-1">
          {domains.slice(0, SHOWN_DOMAINS).map((d, i) => {
            const cert = certs.find((c) => c.domain === d)
            return (
              <li key={d} className="flex min-w-0 items-center gap-1.5 text-xs">
                <span
                  aria-hidden="true"
                  className={`size-1.5 shrink-0 rounded-full ${cert ? (TLS_DOT[cert.status] ?? DOT.warn) : DOT.warn}`}
                />
                <TruncatedText
                  as="a"
                  tagProps={{
                    href: toUrl(d),
                    target: '_blank',
                    rel: 'noreferrer',
                  }}
                  text={d}
                  className="flex-1 font-mono underline-offset-2 hover:underline focus-visible:underline"
                />
                <ToneChip tone={tones[i] ?? 'warn'}>
                  {t(`wiring.tls.${cert?.status ?? 'unknown'}`, {
                    defaultValue: t('wiring.tls.unknown'),
                  })}
                </ToneChip>
              </li>
            )
          })}
        </ul>
      )}
      {domains.length > SHOWN_DOMAINS ? (
        <Link
          to="/apps/$name/domains"
          params={{ name: app.name }}
          className={buttonVariants({ variant: 'ghost', size: 'xs' })}
        >
          {t('wiring.more', { count: domains.length - SHOWN_DOMAINS })}
        </Link>
      ) : null}
    </Group>
  )
}

function Storage({ app }: Readonly<{ app: AppDetail }>) {
  const { t } = useTranslation('appOverview')
  const dbs = linkedDatabases(app)
  const volumes = app.volumes ?? []
  const total = dbs.length + volumes.length
  return (
    <Group
      title={t('wiring.storage')}
      count={total}
      tone={total > 0 ? 'ok' : 'off'}
      storageKey={key(app.name, 'storage')}
    >
      {total === 0 ? (
        <EmptyLink
          text={t('wiring.noStorage')}
          action={t('wiring.addStorage')}
          to="/apps/$name/volumes"
          name={app.name}
        />
      ) : (
        <ul className="space-y-1 text-xs">
          {dbs.map((d) => (
            <li key={`db-${d}`} className="flex min-w-0 gap-1.5">
              <span className="shrink-0 text-muted-foreground">
                {t('wiring.databases')}
              </span>
              <TruncatedText
                as={Link}
                tagProps={{ to: '/databases/$name', params: { name: d } }}
                text={d}
                className="underline underline-offset-2"
              />
            </li>
          ))}
          {volumes.map((v) => (
            <li key={`vol-${v.name}`} className="flex min-w-0 gap-1.5">
              <span className="shrink-0 text-muted-foreground">
                {t('wiring.volumes')}
              </span>
              <TruncatedText text={v.name} className="font-mono" />
            </li>
          ))}
        </ul>
      )}
    </Group>
  )
}

function Env({ app }: Readonly<{ app: AppDetail }>) {
  const { t } = useTranslation('appOverview')
  const vars = Object.keys(app.env ?? {}).length
  const secrets = app.secret_env?.length ?? 0
  return (
    <Group
      title={t('wiring.env')}
      count={vars + secrets}
      tone={vars + secrets > 0 ? 'ok' : 'off'}
      storageKey={key(app.name, 'env')}
    >
      {vars + secrets === 0 ? (
        <EmptyLink
          text={t('wiring.noEnv')}
          action={t('wiring.addEnv')}
          to="/apps/$name/environment"
          name={app.name}
        />
      ) : (
        <p className="text-xs text-muted-foreground">
          {t('wiring.envSummary', { vars, secrets })}
        </p>
      )}
    </Group>
  )
}

const CENTER_TONE: Record<string, WireTone> = {
  success: 'ok',
  info: 'ok',
  accent: 'ok',
  warning: 'warn',
  danger: 'bad',
}

function Center({
  app,
  conditions,
  latest,
  serverOutcome,
}: Readonly<{
  app: AppDetail
  conditions: ReconcileCondition[]
  latest?: DeployAttempt
  serverOutcome?: { outcome?: string; reason?: string }
}>) {
  const { t } = useTranslation('appOverview')
  const source = useGitSource(app.name)
  const git = source.data
  // 404 means no git source; any other failure must not read as image build.
  const gitUnknown =
    source.isError &&
    !git &&
    !(source.error instanceof ApiError && source.error.status === 404)
  const asleep = useAppAsleep(app.name)
  const status = deriveHeroStatus({
    conditions,
    suspended: app.suspended,
    asleep,
    envDirty: app.env_dirty,
    deploying: latest?.status === 'running',
    latestAttemptStatus: latest?.status,
    serverOutcome,
  })
  return (
    <div className="relative min-w-0 space-y-2 rounded-lg border border-border bg-muted/30 p-3">
      <TruncatedText
        as="h3"
        text={app.name}
        className="text-sm font-semibold"
      />
      <div className="flex flex-wrap gap-1">
        {gitUnknown ? null : (
          <Badge variant="muted">
            {git ? t('wiring.buildGit') : t('wiring.buildImage')}
          </Badge>
        )}
        <Badge variant="muted">{t('wiring.port', { port: app.port })}</Badge>
        <Badge variant="muted">
          {t('wiring.replicas', { count: app.replicas })}
        </Badge>
        <Badge variant="muted">
          {t('wiring.strategy', { strategy: app.strategy })}
        </Badge>
      </div>
      <Link
        to="/apps/$name/deploy-settings"
        params={{ name: app.name }}
        search={{ panel: 'strategy' }}
        className={buttonVariants({ variant: 'outline', size: 'xs' })}
      >
        {t('wiring.openSettings')}
      </Link>
      <CenterWires tone={CENTER_TONE[status.tone] ?? 'off'} />
    </div>
  )
}

function LabelLink({
  to,
  name,
  children,
}: Readonly<{
  to: AppTab | '/apps/$name/deploy-settings'
  name: string
  children: ReactNode
}>) {
  return (
    <Link
      to={to}
      params={{ name }}
      className="max-w-full truncate rounded font-medium underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring"
    >
      {children}
    </Link>
  )
}

function Outbound({ app }: Readonly<{ app: AppDetail }>) {
  const { t } = useTranslation('appOverview')
  const dbs = linkedDatabases(app)
  const deps = app.depends_on ?? []
  const registry = registryHost(app.image)
  const nodeTone: WireTone = app.node_name
    ? app.node_offline
      ? 'bad'
      : 'ok'
    : 'off'
  return (
    <div className={WIRING_COLUMN}>
      <h3 className="sr-only">{t('wiring.outTitle')}</h3>
      <WireItem
        tone={dbs.length > 0 ? 'ok' : 'off'}
        icon={<DatabaseGlassIcon />}
        label={
          <LabelLink to="/apps/$name/volumes" name={app.name}>
            {t('wiring.databasesOut')}
          </LabelLink>
        }
        value={
          dbs.length === 0 ? undefined : (
            <span className="flex flex-wrap gap-x-2">
              {dbs.map((d) => (
                <Link
                  key={d}
                  to="/databases/$name"
                  params={{ name: d }}
                  className="text-foreground underline underline-offset-2"
                >
                  {d}
                </Link>
              ))}
            </span>
          )
        }
        chip={dbs.length > 0 ? t('wiring.connected') : t('wiring.none')}
      />
      {deps.length > 0 ? (
        <WireItem
          tone="ok"
          icon={<WaypointsGlassIcon />}
          label={
            <LabelLink to="/apps/$name/deploy-settings" name={app.name}>
              {t('wiring.dependsOn')}
            </LabelLink>
          }
          value={deps.join(', ')}
          chip={t('wiring.connected')}
        />
      ) : null}
      <WireItem
        tone={nodeTone}
        icon={<ServerGlassIcon />}
        label={
          <LabelLink to="/apps/$name/deploy-settings" name={app.name}>
            {t('wiring.node')}
          </LabelLink>
        }
        value={
          app.node_name
            ? `${app.node_name}${app.node_offline ? ` (${t('wiring.offline')})` : ''}`
            : t('wiring.noNode')
        }
        chip={
          app.node_name
            ? app.node_offline
              ? t('wiring.offline')
              : t('wiring.connected')
            : t('wiring.none')
        }
      />
      {registry ? (
        <WireItem
          tone="ok"
          icon={<ContainerRegistryGlassIcon />}
          label={
            <LabelLink to="/apps/$name/deploy-settings" name={app.name}>
              {t('wiring.registry')}
            </LabelLink>
          }
          value={<span className="font-mono">{registry}</span>}
          chip={t('wiring.connected')}
        />
      ) : null}
    </div>
  )
}

/** Retry line for the reads the diagram cannot show truthfully without. */
function WiringLoadError({ name }: Readonly<{ name: string }>) {
  const certs = useOptionalCertificates()
  const source = useGitSource(name)
  // 403 and 501 stay quiet; a 404 git source just means none is connected.
  const failed = [
    { query: certs, quiet: [403, 501] },
    { query: source, quiet: [403, 404, 501] },
  ].filter(
    ({ query, quiet }) =>
      query.isError &&
      !query.data &&
      !(query.error instanceof ApiError && quiet.includes(query.error.status)),
  )
  const first = failed[0]
  if (!first) return null
  return (
    <LoadError
      error={first.query.error}
      onRetry={() => failed.forEach(({ query }) => void query.refetch())}
    />
  )
}

/** How the app is wired: what feeds it on the left, the app itself, and what it reaches on the right. */
export function AppWiring({
  app,
  conditions,
  latest,
  serverOutcome,
}: Readonly<{
  app: AppDetail
  conditions: ReconcileCondition[]
  latest?: DeployAttempt
  serverOutcome?: { outcome?: string; reason?: string }
}>) {
  const { t } = useTranslation('appOverview')
  return (
    <section
      aria-labelledby="app-wiring-title"
      className="@container space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <h2 id="app-wiring-title" className="text-sm font-semibold">
        {t('wiring.title')}
      </h2>
      <WiringLoadError name={app.name} />
      <div className={WIRING_GRID}>
        <div className={WIRING_COLUMN}>
          <Domains app={app} />
          <Storage app={app} />
          <Env app={app} />
        </div>
        <Center
          app={app}
          conditions={conditions}
          latest={latest}
          serverOutcome={serverOutcome}
        />
        <Outbound app={app} />
      </div>
    </section>
  )
}
