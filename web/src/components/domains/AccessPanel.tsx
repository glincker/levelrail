import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { InfoTip } from '@/components/kit/InfoTip'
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
import { ProxySetupCard } from '../ProxySetupCard'
import { SetupStepHint } from '../getStarted/SetupStepHint'
import { dashboardTarget } from '../../lib/accessSetup'
import { AccessChecks } from './AccessChecks'
import { ApplyAccessDialog } from './AccessSuggestionBanner'
import { ReachabilityPill } from './ReachabilityPill'
import { DnsRecordsTable, ServerAddressDetails } from './ServerAddressCard'
import { LazyCloudflareReachNote } from '../cloudflareSource/lazy'

const ANCHOR = 'access'

// Own chunk so the Domains route stays inside its size budget.
const RoutesStrip = lazy(() => import('./AccessRoutesStrip'))

function HeaderStatus() {
  const { t } = useTranslation('domains')
  const { data: parked = [] } = useParkedDomains()
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <span className="flex items-center gap-1 text-xs text-muted-foreground">
        {t('statusBar.portsLabel')}
        <InfoTip compact label={t('statusBar.portsLabel')}>
          {t('statusBar.portsTip')}
        </InfoTip>
        <ReachabilityPill fallback={<span>{t('statusBar.unknown')}</span>} />
      </span>
      {parked.length > 0 ? (
        <a
          href="#parked-domains-heading"
          className="rounded-md text-xs text-muted-foreground underline underline-offset-4 outline-none hover:opacity-80 focus-visible:ring-2 focus-visible:ring-ring"
        >
          {t('statusBar.parked', { count: parked.length })}
        </a>
      ) : null}
    </div>
  )
}

function Choices({ setup, onAdd }: { setup: AccessSetup; onAdd: () => void }) {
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
    return linked || current?.state === 'incomplete' ? setup.mode : null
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
  const values: Partial<Record<AccessMode, string>> = {}
  for (const o of setup.options) values[o.mode] = summary(o)
  const option = setup.options.find((o) => o.mode === viewing)
  const addressProblem = Boolean(
    address && (address.behind_nat || address.tls_terminated_upstream),
  )
  const chosen = setup.mode_source === 'chosen' && setup.mode === viewing

  return (
    <div ref={ref} className="space-y-2">
      <Suspense
        fallback={
          <div aria-hidden="true" className="min-h-40 rounded-lg bg-muted/30" />
        }
      >
        <RoutesStrip
          setup={setup}
          values={values}
          viewing={viewing}
          addressProblem={addressProblem}
          isRoot={isRoot}
          onSelect={(mode) => {
            setViewing(viewing === mode ? null : mode)
          }}
          onAdd={onAdd}
        />
      </Suspense>
      {option ? (
        <div
          role="group"
          aria-label={t(`mode.${option.mode}.name`)}
          className="space-y-2 rounded-lg bg-muted/40 px-3 py-2 ring-1 ring-foreground/10 ring-inset"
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
            <LazyCloudflareReachNote mode={option.mode} />
          ) : null}
          {option.mode === 'domain' ? (
            <p className="text-xs text-muted-foreground">
              {t('localNamesHint')}
            </p>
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

// Ports, the three ways to reach this server and what each still needs.
export function AccessPanel({ onAdd }: { onAdd: () => void }) {
  const { t } = useTranslation('accessSetup')
  const { data: setup, isError } = useAccessSetup()
  const { data: proxy } = useProxyIntegration()
  const proxyDetected = Boolean(proxy && proxy.detected.kind !== 'none')

  return (
    <div className="space-y-3">
      <section
        id={ANCHOR}
        aria-labelledby="access-panel-title"
        className="scroll-mt-24"
      >
        <Card size="sm">
          <CardContent className="space-y-2">
            <h2 id="access-panel-title" className="text-sm font-semibold">
              {t('title')}
            </h2>
            <HeaderStatus />
            {setup ? <Choices setup={setup} onAdd={onAdd} /> : null}
            {isError ? <ServerAddressDetails /> : null}
            <SetupStepHint step="app_domain" />
          </CardContent>
        </Card>
      </section>
      {proxyDetected ? <ProxySetupCard /> : null}
    </div>
  )
}

// ref: a35377797675
