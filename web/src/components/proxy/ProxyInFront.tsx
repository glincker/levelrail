// "Proxy in front": one slim row of provider chips with the one in use marked.
// Picking a chip opens that provider's setup.
import { lazy, Suspense, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import type {
  ProxyIntegration,
  ProxyProviderKind,
} from '../../queries/proxyIntegration'
import { ProviderMark } from './ProviderMark'
import { FALLBACK_PROVIDERS } from './proxyProviders'

const ProxySetupModal = lazy(() => import('./ProxySetupModal'))

export function ProxyInFront({
  data,
  pending,
  failed,
  checking,
  refetch,
  restartPolling,
  opened,
  onOpen,
  onClose,
  onAddDomain,
}: {
  data: ProxyIntegration | null
  pending: boolean
  failed: boolean
  checking: boolean
  refetch: () => unknown
  restartPolling: () => void
  opened: ProxyProviderKind | null
  onOpen: (kind: ProxyProviderKind) => void
  onClose: () => void
  onAddDomain: () => void
}) {
  const { t } = useTranslation('proxyPage')
  const { t: tp } = useTranslation('domainProxy')
  const id = useId()
  const providers = data?.providers ?? FALLBACK_PROVIDERS
  const current = data ? (data.provider ?? 'embedded') : null
  // Opened flows stay mounted, so closing keeps what was typed. Switching back
  // to the built-in ingress drops the others: their results are stale.
  const [seen, setSeen] = useState<{
    provider: ProxyProviderKind | null
    kinds: ProxyProviderKind[]
  }>({ provider: current, kinds: [] })
  const switchedBack =
    current === 'embedded' &&
    seen.provider !== null &&
    seen.provider !== 'embedded'
  const kept = switchedBack ? [] : seen.kinds
  const kinds = opened && !kept.includes(opened) ? [...kept, opened] : kept
  if (seen.provider !== current || kinds.length !== seen.kinds.length) {
    setSeen({ provider: current, kinds })
  }

  return (
    <section
      id="proxy-in-front"
      aria-labelledby={`${id}-title`}
      className="flex min-w-0 flex-wrap items-center gap-2"
    >
      <h2 id={`${id}-title`} className="mr-1 text-sm font-semibold">
        {t('software.title')}
      </h2>
      {!data && pending ? <Skeleton className="h-10 w-96 max-w-full" /> : null}
      {!data && !pending ? (
        <div className="flex flex-wrap items-center gap-3 rounded-lg bg-muted px-3 py-1.5 text-sm">
          <span>
            {failed ? t('software.loadFailed') : t('software.unavailable')}
          </span>
          <Button size="sm" variant="outline" onClick={() => void refetch()}>
            {t('retry')}
          </Button>
        </div>
      ) : null}
      {data ? (
        <TooltipProvider delay={150}>
          <ul className="flex min-w-0 flex-wrap gap-2">
            {providers.map((p) => {
              const active = p.kind === current
              const about = `${id}-${p.kind}`
              return (
                <li key={p.kind}>
                  <Tooltip>
                    <TooltipTrigger
                      render={
                        <button
                          type="button"
                          aria-current={active ? 'true' : undefined}
                          aria-haspopup="dialog"
                          aria-describedby={about}
                          onClick={() => onOpen(p.kind)}
                          className={cn(
                            'flex h-10 cursor-pointer items-center gap-2 rounded-lg bg-card pr-3 pl-1.5 text-sm font-medium shadow-sm ring-1 ring-border outline-none hover:bg-accent focus-visible:ring-2 focus-visible:ring-ring',
                            active && 'bg-primary/5 ring-2 ring-primary',
                          )}
                        />
                      }
                    >
                      <ProviderMark kind={p.kind} className="size-7" />
                      {tp(`proxyPicker.provider.${p.kind}`)}
                      {active ? (
                        <>
                          <CircleCheckGlassIcon
                            className="size-4 text-primary"
                            aria-hidden="true"
                          />
                          <span className="sr-only">{t('inFront.active')}</span>
                        </>
                      ) : p.detected ? (
                        <span className="text-xs font-normal text-muted-foreground">
                          {tp('proxyPicker.detected')}
                        </span>
                      ) : null}
                    </TooltipTrigger>
                    <TooltipContent variant="card" side="bottom">
                      {t(`inFront.does.${p.kind}`)}
                    </TooltipContent>
                  </Tooltip>
                  <span id={about} className="sr-only">
                    {t(`inFront.does.${p.kind}`)}
                  </span>
                </li>
              )
            })}
          </ul>
        </TooltipProvider>
      ) : null}
      {data ? (
        <Suspense fallback={null}>
          {kinds.map((kind) => (
            <ProxySetupModal
              key={kind}
              open={opened === kind}
              kind={kind}
              data={data}
              checking={checking}
              refetch={refetch}
              restartPolling={restartPolling}
              onClose={onClose}
              onSwitchBack={() => onOpen('embedded')}
              onAddDomain={() => {
                onClose()
                onAddDomain()
              }}
            />
          ))}
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: b89109d187de
