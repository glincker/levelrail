import { useEffect, useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  GlobeGlassIcon,
  PlusGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { SelectableCard } from '@/components/ui/selectable-card'
import { InfoTip } from '@/components/kit/InfoTip'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useAccessSetup,
  useUpdateAccessSetup,
  type AccessField,
  type AccessMode,
  type AccessOption,
  type AccessSetup,
} from '../../queries/accessSetup'
import { useParkedDomains } from '../../queries/parkedDomains'
import { useProxyIntegration } from '../../queries/proxyIntegration'
import { useServerAddress } from '../../queries/serverAddress'
import { usePublicIp } from '../../lib/publicIp'
import { usePlatformStatus } from '../platform/usePlatformStatus'
import { ProxySetupCard } from '../ProxySetupCard'
import { SetupStepHint } from '../getStarted/SetupStepHint'
import { BrandIcon } from '../BrandIcon'
import { dashboardTarget } from '../../lib/accessSetup'
import { AccessChecks } from './AccessChecks'
import { ApplyAccessDialog } from './AccessSuggestionBanner'
import { ReachabilityPill } from './ReachabilityPill'
import { DnsRecordsTable, ServerAddressDetails } from './ServerAddressCard'
import { CloudflareReachNote } from '../cloudflareSource/CloudflareReachNote'

const ANCHOR = 'access'

const STATE_BADGE = {
  ready: 'success',
  incomplete: 'warning',
  not_set_up: 'muted',
} as const

function ModeIcon({ mode }: { mode: AccessMode }) {
  if (mode === 'tunnel') {
    return <BrandIcon name="cloudflare" className="size-5" />
  }
  const Icon = mode === 'ip' ? ServerGlassIcon : GlobeGlassIcon
  return <Icon className="size-5" aria-hidden="true" />
}

function HeaderStatus({ onAdd }: { onAdd: () => void }) {
  const { t } = useTranslation('domains')
  const { httpsOff } = usePlatformStatus()
  const { data: parked = [] } = useParkedDomains()
  return (
    <>
      <span className="flex items-center gap-1 text-xs text-muted-foreground">
        {t('statusBar.httpsLabel')}
        <InfoTip label={t('statusBar.httpsLabel')}>
          {t('statusBar.httpsTip')}
        </InfoTip>
        {httpsOff === undefined ? (
          <span>{t('statusBar.unknown')}</span>
        ) : (
          <Badge variant={httpsOff ? 'warning' : 'success'}>
            {httpsOff ? t('statusBar.httpsOff') : t('statusBar.httpsOn')}
          </Badge>
        )}
      </span>
      <span className="flex items-center gap-1 text-xs text-muted-foreground">
        {t('statusBar.portsLabel')}
        <InfoTip label={t('statusBar.portsLabel')}>
          {t('statusBar.portsTip')}
        </InfoTip>
        <ReachabilityPill fallback={<span>{t('statusBar.unknown')}</span>} />
      </span>
      <span className="flex flex-wrap items-center gap-3 sm:ml-auto">
        {parked.length > 0 ? (
          <a
            href="#parked-domains-heading"
            className="rounded-md hover:opacity-80"
          >
            <Badge variant="muted">
              {t('statusBar.parked', { count: parked.length })}
            </Badge>
          </a>
        ) : null}
        {httpsOff ? (
          <Link
            to="/settings/platform/https"
            className={cn(buttonVariants({ size: 'sm' }))}
          >
            {t('statusBar.enableHttps')}
          </Link>
        ) : (
          <Button type="button" size="sm" onClick={onAdd}>
            <PlusGlassIcon size="1.4em" />
            {t('page.add')}
          </Button>
        )}
      </span>
    </>
  )
}

function Choices({ setup }: { setup: AccessSetup }) {
  const { t } = useTranslation('accessSetup')
  const isRoot = useIsRoot()
  const { refetch } = useAccessSetup()
  const choose = useUpdateAccessSetup()
  const { data: address } = useServerAddress()
  const ip = usePublicIp().ip
  const ref = useRef<HTMLDivElement>(null)
  const [viewing, setViewing] = useState<AccessMode | null>(() => {
    const current = setup.options.find((o) => o.mode === setup.mode)
    const linked = window.location.hash === `#${ANCHOR}`
    return linked || current?.state !== 'ready' ? setup.mode : null
  })
  const [pending, setPending] = useState<
    { field: AccessField; to: string }[] | null
  >(null)

  useEffect(() => {
    if (window.location.hash === `#${ANCHOR}`) {
      ref.current?.scrollIntoView({ block: 'center' })
    }
  }, [])

  const summary = (o: AccessOption) => {
    if (o.mode === 'ip') return ip ?? t('mode.ip.none')
    const chosen = o.mode === 'domain' ? setup.domain : ''
    return chosen || dashboardTarget(o) || t(`mode.${o.mode}.none`)
  }
  const option = setup.options.find((o) => o.mode === viewing)
  const addressProblem = Boolean(
    address && (address.behind_nat || address.tls_terminated_upstream),
  )
  const chosen = setup.mode_source === 'chosen' && setup.mode === viewing

  return (
    <div ref={ref} className="space-y-2">
      <div className="grid gap-2 sm:grid-cols-3">
        {setup.options.map((o) => (
          <SelectableCard
            key={o.mode}
            selected={viewing === o.mode}
            onSelect={() => {
              setViewing(viewing === o.mode ? null : o.mode)
            }}
            className="min-w-0 space-y-1 p-3"
          >
            <span className="flex items-center gap-2 pr-4 text-sm font-medium">
              <ModeIcon mode={o.mode} />
              {t(`mode.${o.mode}.name`)}
            </span>
            <span className="block truncate font-mono text-xs text-muted-foreground">
              {summary(o)}
            </span>
            <span className="flex flex-wrap items-center gap-1">
              <Badge variant={STATE_BADGE[o.state]}>
                {t(`state.${o.state}`)}
              </Badge>
              {o.mode === setup.mode ? (
                <Badge variant="muted">{t(`inUse.${setup.mode_source}`)}</Badge>
              ) : null}
              {o.mode === 'ip' && addressProblem ? (
                <Badge variant="warning">{t('mode.ip.check')}</Badge>
              ) : null}
            </span>
          </SelectableCard>
        ))}
      </div>
      {option ? (
        <div
          role="group"
          aria-label={t(`mode.${option.mode}.name`)}
          className="space-y-2 rounded-md border border-border px-3 py-2"
        >
          <div className="flex flex-wrap items-center gap-2">
            <p className="min-w-0 flex-1 text-xs text-muted-foreground">
              {t(`mode.${option.mode}.help`)}
            </p>
            {!isRoot ? (
              <span className="text-xs text-muted-foreground">
                {t('readOnly')}
              </span>
            ) : chosen ? null : (
              <Button
                type="button"
                size="xs"
                variant="outline"
                disabled={choose.isPending}
                onClick={() => {
                  choose.mutate({ mode: option.mode })
                }}
              >
                {t('choose')}
              </Button>
            )}
          </div>
          {choose.error ? (
            <p role="alert" className="text-xs text-destructive">
              {choose.error.message}
            </p>
          ) : null}
          {option.mode === 'domain' || option.mode === 'tunnel' ? (
            <CloudflareReachNote mode={option.mode} />
          ) : null}
          {option.mode === 'ip' ? <ServerAddressDetails /> : null}
          <AccessChecks
            option={
              option.mode === 'ip'
                ? {
                    ...option,
                    // The address rows above already show a detected address.
                    checks: option.checks.filter(
                      (c) => c.id !== 'public_ip' || c.state !== 'ok',
                    ),
                  }
                : option
            }
            setup={setup}
            isRoot={isRoot}
            onView={setViewing}
            onApply={(field, to) => {
              setPending([{ field, to }])
            }}
            onRecheck={() => {
              void refetch()
            }}
          />
          {option.dns_records.length > 0 ? (
            <div className="space-y-1">
              <p className="text-xs font-medium">{t('records')}</p>
              <DnsRecordsTable records={option.dns_records} />
            </div>
          ) : null}
        </div>
      ) : null}
      <ApplyAccessDialog
        changes={pending}
        onClose={() => {
          setPending(null)
        }}
      />
    </div>
  )
}

// HTTPS, ports, the three ways to reach this server and what each still needs.
export function AccessPanel({ onAdd }: { onAdd: () => void }) {
  const { t } = useTranslation('accessSetup')
  const { data: setup, isError } = useAccessSetup()
  const { data: proxy } = useProxyIntegration()
  const proxyDetected = Boolean(proxy && proxy.detected.kind !== 'none')

  return (
    <div className="space-y-3">
      <SetupStepHint step="app_domain" />
      <section
        id={ANCHOR}
        aria-labelledby="access-panel-title"
        className="scroll-mt-4 space-y-2 rounded-lg border border-border bg-card p-3"
      >
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5">
          <h2 id="access-panel-title" className="text-sm font-semibold">
            {t('title')}
          </h2>
          <HeaderStatus onAdd={onAdd} />
        </div>
        {setup ? <Choices setup={setup} /> : null}
        {isError ? <ServerAddressDetails /> : null}
      </section>
      {proxyDetected ? <ProxySetupCard /> : null}
    </div>
  )
}

// ref: a35377797675
