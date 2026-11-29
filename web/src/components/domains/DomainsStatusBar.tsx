import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  ChevronDownGlassIcon,
  CopyGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { InfoTip } from '@/components/kit/InfoTip'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { cn } from '@/lib/utils'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { useServerAddress } from '../../queries/serverAddress'
import { usePublicIp } from '../../lib/publicIp'
import { useParkedDomains } from '../../queries/parkedDomains'
import { useProxyIntegration } from '../../queries/proxyIntegration'
import { usePlatformStatus } from '../platform/usePlatformStatus'
import { ProxySetupCard } from '../ProxySetupCard'
import { SetupStepHint } from '../getStarted/SetupStepHint'
import { ReachabilityPill } from './ReachabilityPill'
import { ServerAddressCard } from './ServerAddressCard'

function StatusItem({
  label,
  tip,
  children,
}: {
  label: string
  tip: string
  children: ReactNode
}) {
  return (
    <div className="flex min-w-0 items-center gap-1.5 max-sm:basis-full">
      <span className="flex shrink-0 items-center gap-0.5 text-xs text-muted-foreground">
        {label}
        <InfoTip label={label}>{tip}</InfoTip>
      </span>
      <div className="flex min-h-6 min-w-0 items-center">{children}</div>
    </div>
  )
}

// One bar for HTTPS, address, reachability and parked count, with the one
// primary action on the right. Setup hint and address details sit in the disclosure.
export function DomainsStatusBar({ onAdd }: { onAdd: () => void }) {
  const { t } = useTranslation('domains')
  const { httpsOff } = usePlatformStatus()
  const { data: address } = useServerAddress()
  const { data: proxy } = useProxyIntegration()
  const { data: parked = [] } = useParkedDomains()
  const { copied, copy } = useCopyToClipboard()
  const [open, setOpen] = useState(false)

  const publicIp = usePublicIp()
  const ip = publicIp.ip
  const addressProblem = Boolean(
    address && (!ip || address.behind_nat || address.tls_terminated_upstream),
  )
  const proxyDetected = Boolean(proxy && proxy.detected.kind !== 'none')

  return (
    <div className="space-y-3">
      <Collapsible open={open} onOpenChange={setOpen}>
        <div
          role="region"
          aria-label={t('statusBar.label')}
          className="flex flex-wrap items-center gap-x-5 gap-y-1.5 rounded-lg border border-border bg-card px-3 py-1.5 text-sm"
        >
          <StatusItem
            label={t('statusBar.addressLabel')}
            tip={t('statusBar.addressTip')}
          >
            {ip ? (
              <span className="flex min-w-0 flex-wrap items-center gap-1">
                <span className="min-w-0 break-all font-mono text-foreground">
                  {ip}
                </span>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  className="shrink-0"
                  aria-label={
                    copied
                      ? t('serverAddress.copied')
                      : t('serverAddress.copy', { value: ip })
                  }
                  onClick={() => {
                    copy(ip)
                  }}
                >
                  {copied ? (
                    <CheckGlassIcon size="1.4em" />
                  ) : (
                    <CopyGlassIcon size="1.4em" />
                  )}
                </Button>
                {httpsOff === false && addressProblem ? (
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={() => {
                      setOpen(true)
                    }}
                  >
                    {t('statusBar.fixAddress')}
                  </Button>
                ) : null}
              </span>
            ) : (
              <span className="text-muted-foreground">
                {publicIp.status === 'unknown'
                  ? t('card.noPublicIp', { ns: 'https' })
                  : null}
              </span>
            )}
          </StatusItem>
          <StatusItem
            label={t('statusBar.httpsLabel')}
            tip={t('statusBar.httpsTip')}
          >
            {httpsOff === undefined ? (
              <span className="text-muted-foreground">
                {t('statusBar.unknown')}
              </span>
            ) : (
              <Badge variant={httpsOff ? 'warning' : 'success'}>
                {httpsOff ? t('statusBar.httpsOff') : t('statusBar.httpsOn')}
              </Badge>
            )}
          </StatusItem>
          <StatusItem
            label={t('statusBar.portsLabel')}
            tip={t('statusBar.portsTip')}
          >
            <ReachabilityPill
              fallback={
                <span className="text-muted-foreground">
                  {t('statusBar.unknown')}
                </span>
              }
            />
          </StatusItem>
          <div className="flex flex-wrap items-center gap-3 sm:ml-auto">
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
            <CollapsibleTrigger className="flex w-auto items-center gap-1 text-xs text-muted-foreground hover:text-foreground">
              {t('statusBar.details')}
              <ChevronDownGlassIcon className="size-4.5" aria-hidden="true" />
            </CollapsibleTrigger>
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
          </div>
        </div>
        <CollapsiblePanel className="space-y-3 pt-3">
          <SetupStepHint step="app_domain" />
          <ServerAddressCard />
        </CollapsiblePanel>
      </Collapsible>
      {proxyDetected ? <ProxySetupCard /> : null}
    </div>
  )
}
