import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { FieldLabel, SectionTitle } from '@/components/ui/typography'
import {
  ArrowRightGlassIcon,
  CheckGlassIcon,
  CloudGlassIcon,
  CopyGlassIcon,
  GlobeGlassIcon,
  PackageGlassIcon,
  Share2GlassIcon,
  WifiHighGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import type { AppDetail } from '../types/appDetail'
import { useAppNetwork } from '../queries/appNetwork'
import { useAppAsleep } from '../queries/appSleep'
import { AppUpstreamControl } from './AppUpstreamControl'
import { DomainDnsCheck } from './DomainDnsCheck'
import { DomainBasicAuthControl } from './DomainBasicAuthControl'
import { DomainAuthGateControl } from './DomainAuthGateControl'
import { AppLoginGateControl } from './AppLoginGateControl'
import { GuestLinkCard } from './apps/GuestLinkCard'
import { PublishedPortsField } from './PublishedPortsField'
import { FallbackBetaNote } from './FallbackBetaNote'
import { LoadError } from './LoadError'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Renders the actual, live traffic path for an app: domain (if any)
// through the embedded Caddy ingress, to whatever host port Docker
// currently has this app's container bound to, down to the container's
// own declared port. GET /api/v1/apps/{name}/network
// (internal/api/network.go) supplies the host-port half; the domain
// half reuses DomainDnsCheck (queries/domainCheck.ts) exactly as
// DomainEditor already does, rather than a second implementation of the
// same DNS-routing check.
export function AppNetworkPanel({ app }: { app: AppDetail }) {
  const { t } = useTranslation('https')
  const {
    data: network,
    isLoading,
    isError,
    error,
    refetch,
  } = useAppNetwork(app.name)
  const failed = isError && !network
  const domains = app.domains ?? []
  const running = network?.running ?? false
  const asleep = useAppAsleep(app.name)
  const { t: tRows } = useTranslation('appRows')
  const hostPort = network?.host_port
  const fallbackURL = network?.fallback_url
  // pinnedHostPort is the configured value (PortEditor), independent of
  // whether a container is actually running right now; hostPort above is
  // the live value Docker actually bound, only meaningful while running
  // (networkResource's own doc comment, internal/api/network.go). Shown
  // separately so a pin an operator just saved but hasn't redeployed yet
  // reads as "will be :N once running", not the same "not running" text
  // an app with no pin at all gets.
  const pinnedHostPort = app.host_port ?? undefined

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Share2GlassIcon className="size-5" />
          {t('networkTab.title')}
        </CardTitle>
        <CardDescription>{t('networkTab.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-5">
        {failed ? (
          <LoadError error={error} onRetry={() => void refetch()} />
        ) : null}
        {/* An unread status must not be shown as "Not running". */}
        <div className={failed ? 'hidden' : 'space-y-5'}>
          <TrafficPath
            domains={domains}
            fallbackURL={fallbackURL}
            containerPort={app.port}
            hostPort={hostPort}
            pinnedHostPort={pinnedHostPort}
            running={running}
            isLoading={isLoading}
          />

          <div className="flex flex-wrap items-center gap-x-8 gap-y-3 text-sm">
            <FlowField label={t('networkTab.containerPort')}>
              <span className="font-mono">:{app.port}</span>
            </FlowField>
            <FlowField label={t('networkTab.hostPort')}>
              {running && hostPort ? (
                <span className="font-mono">:{hostPort}</span>
              ) : (
                <span className="text-muted-foreground italic">
                  {running
                    ? t('networkTab.hostPortUnknown')
                    : pinnedHostPort
                      ? t('networkTab.hostPortPinned', { port: pinnedHostPort })
                      : t('networkTab.hostPortNone')}
                </span>
              )}
            </FlowField>
            {app.published_ports?.length ? (
              <FlowField label={t('network.publishedPorts')}>
                <PublishedPortsField ports={app.published_ports} />
              </FlowField>
            ) : null}
            <FlowField label={t('networkTab.status')}>
              <Badge variant={running && !asleep ? 'success' : 'muted'}>
                {asleep
                  ? tRows('status.asleep')
                  : running
                    ? t('networkTab.running')
                    : t('networkTab.notRunning')}
              </Badge>
            </FlowField>
          </div>
        </div>

        <AppUpstreamControl appName={app.name} />

        <div className="border-t border-border pt-4">
          <SectionTitle as="h3">{t('networkTab.domains')}</SectionTitle>
          {domains.length === 0 ? (
            <div className="mt-2 space-y-2">
              {fallbackURL ? (
                <FallbackURLRow url={fallbackURL} />
              ) : (
                <div className="space-y-1 text-sm text-muted-foreground">
                  <p>{t('networkTab.noDomainDirect')}</p>
                  {network && !network.fallback_enabled ? (
                    <p>
                      {t('network.off')}{' '}
                      <Link to="/domains" className="underline">
                        {t('network.offAction')}
                      </Link>
                    </p>
                  ) : null}
                  {network?.fallback_enabled && !network.public_host ? (
                    <p>{t('network.noPublicHost')}</p>
                  ) : null}
                </div>
              )}
              <Link
                to="/apps/$name/domains"
                params={{ name: app.name }}
                className={buttonVariants({ variant: 'outline', size: 'sm' })}
              >
                {t('networkTab.connect')}
              </Link>
            </div>
          ) : (
            <div className="mt-3 space-y-2">
              <AppLoginGateControl appName={app.name} />
              <GuestLinkCard appName={app.name} />
              {domains.map((domain) => (
                <div key={domain} className="space-y-1.5">
                  <DomainDnsCheck appName={app.name} domain={domain} />
                  <DomainBasicAuthControl appName={app.name} domain={domain} />
                  <DomainAuthGateControl appName={app.name} domain={domain} />
                </div>
              ))}
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  )
}

// FallbackURLRow shows the zero-config sslip.io URL an app with no
// operator-configured domain gets automatically (network.fallback_url,
// see internal/api/network.go and ingress.FallbackDomain): a real,
// copyable HTTPS link, not just "no domain configured" text, since this
// URL already works the moment the container is running.
function FallbackURLRow({ url }: { url: string }) {
  const [copied, setCopied] = useState(false)
  const { t } = useTranslation('https')

  return (
    <div className="space-y-1.5">
      <p className="text-sm text-muted-foreground">
        {t('networkTab.zeroConfigUrl')}
      </p>
      <div className="flex items-center gap-2 rounded-md bg-muted/50 p-2">
        <a
          href={url}
          target="_blank"
          rel="noreferrer"
          className="min-w-0 flex-1 overflow-x-auto text-xs break-all font-mono text-foreground hover:underline"
        >
          {url}
        </a>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            void copyText(url, () => {
              setCopied(true)
              setTimeout(() => setCopied(false), 2000)
            })
          }}
        >
          {copied ? (
            <CheckGlassIcon size="1.4em" />
          ) : (
            <CopyGlassIcon size="1.4em" />
          )}
          {copied ? t('networkTab.copied') : t('networkTab.copy')}
        </Button>
      </div>
      <FallbackBetaNote url={url} />
    </div>
  )
}

function FlowField({
  label,
  children,
}: {
  label: string
  children: React.ReactNode
}) {
  return (
    <div className="min-w-0">
      <FieldLabel as="dt">{label}</FieldLabel>
      <dd className="mt-0.5 flex min-w-0 items-center text-sm text-foreground">
        {children}
      </dd>
    </div>
  )
}

// The at-a-glance chain: domain -> Caddy -> host:port -> container port,
// each hop separated by an arrow so an operator can read left to right
// exactly how a request travels, without needing to already know what
// Caddy or a Docker host-port mapping are.
function TrafficPath({
  domains,
  fallbackURL,
  containerPort,
  hostPort,
  pinnedHostPort,
  running,
  isLoading,
}: {
  domains: string[]
  fallbackURL?: string
  containerPort: number
  hostPort?: number
  pinnedHostPort?: number
  running: boolean
  isLoading: boolean
}) {
  const { t } = useTranslation('https')
  const fallbackHost = fallbackURL?.replace(/^https?:\/\//, '')
  return (
    <div className="flex flex-wrap items-center gap-2">
      <PathNode
        icon={GlobeGlassIcon}
        label={domains[0] ?? fallbackHost ?? t('networkTab.noDomain')}
        sublabel={
          domains.length > 1
            ? t('networkTab.more', { n: domains.length - 1 })
            : domains.length === 0 && fallbackHost
              ? t('networkTab.zeroConfig')
              : undefined
        }
        muted={domains.length === 0 && !fallbackHost}
      />
      <ArrowRightGlassIcon className="size-5 shrink-0 text-muted-foreground" />
      <PathNode
        icon={CloudGlassIcon}
        label="Caddy"
        sublabel={t('networkTab.ingress')}
      />
      <ArrowRightGlassIcon className="size-5 shrink-0 text-muted-foreground" />
      <PathNode
        icon={WifiHighGlassIcon}
        label={
          running && hostPort
            ? `:${hostPort}`
            : pinnedHostPort
              ? t('networkTab.pendingPort', { port: pinnedHostPort })
              : t('networkTab.noHostPort')
        }
        sublabel={t('networkTab.thisMachine')}
        muted={!running || !hostPort}
      />
      <ArrowRightGlassIcon className="size-5 shrink-0 text-muted-foreground" />
      <PathNode
        icon={PackageGlassIcon}
        label={`:${containerPort}`}
        sublabel={t('networkTab.container')}
      />
      {isLoading ? (
        <span className="ml-auto text-xs text-muted-foreground">
          {t('networkTab.checking')}
        </span>
      ) : null}
    </div>
  )
}

function PathNode({
  icon: NodeIcon,
  label,
  sublabel,
  muted,
}: {
  icon: UiIcon
  label: string
  sublabel?: string
  muted?: boolean
}) {
  return (
    <div
      className={`flex items-center gap-2 rounded-md border px-2.5 py-1.5 ${
        muted
          ? 'border-border bg-background text-muted-foreground opacity-70'
          : 'border-border bg-background text-foreground'
      }`}
    >
      <NodeIcon className="size-5 shrink-0" />
      <div className="min-w-0 leading-tight">
        <TruncatedText
          as="p"
          text={label}
          className="truncate text-xs font-medium"
        />
        {sublabel ? (
          <TruncatedText
            as="p"
            text={sublabel}
            className="truncate text-xs text-muted-foreground"
          />
        ) : null}
      </div>
    </div>
  )
}
