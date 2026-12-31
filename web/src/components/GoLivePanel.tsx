import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  CloudGlassIcon,
  ExternalLinkGlassIcon,
  LoaderCircleGlassIcon,
  PointerGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import {
  useGoLiveStatus,
  type DomainDnsResult,
  type GoLiveResult,
  type GoLiveStep,
} from '../queries/goLive'
import { formatDate } from '@/lib/formatDate'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import { RetryCert } from './status/actions/RetryCertAction'

function StepIcon({ state }: { state: GoLiveStep['state'] }) {
  const cls = 'mt-0.5 size-4 shrink-0'
  switch (state) {
    case 'done':
      return (
        <CircleCheckGlassIcon
          size="1.4em"
          className={`${cls} text-emerald-600`}
          aria-hidden="true"
        />
      )
    case 'pending':
      return (
        <SpinIcon
          icon={LoaderCircleGlassIcon}
          size="1.4em"
          className={`${cls} text-muted-foreground lr-spin`}
          aria-hidden="true"
        />
      )
    case 'failed':
    case 'conflict':
      return (
        <CircleAlertGlassIcon
          size="1.4em"
          className={`${cls} text-destructive`}
          aria-hidden="true"
        />
      )
    case 'manual':
      return (
        <PointerGlassIcon
          size="1.4em"
          className={`${cls} text-amber-600`}
          aria-hidden="true"
        />
      )
    default:
      return (
        <CircleMinusGlassIcon
          size="1.4em"
          className={`${cls} text-muted-foreground`}
          aria-hidden="true"
        />
      )
  }
}

// Plain-language line for a step, from the structured fields so it can be
// translated; the server's own detail is the fallback.
function useStepText() {
  const { t } = useTranslation('domains')
  return (step: GoLiveStep): string => {
    if (step.id === 'dns' && step.state === 'done' && step.provider) {
      return t('goLive.text.dnsDone', { provider: step.provider })
    }
    if (step.id === 'propagation' && step.state === 'pending') {
      const seen = step.resolvers?.find((r) => (r.addresses?.length ?? 0) > 0)
      return seen
        ? t('goLive.text.propagatingSeen', { resolver: seen.name })
        : t('goLive.text.propagatingWaiting')
    }
    if (step.id === 'certificate' && step.state === 'done' && step.issuer) {
      return t('goLive.text.certDone', {
        issuer: step.issuer,
        date: step.not_after ? formatDate(new Date(step.not_after)) : '',
      })
    }
    if (step.state === 'skipped' && step.detail) {
      return t('goLive.text.skipped', { reason: step.detail })
    }
    return step.detail ?? ''
  }
}

function ConnectProviderPrompt() {
  const { t } = useTranslation('domains')
  return (
    <p className="text-xs text-muted-foreground">
      <CloudGlassIcon className="mr-1 inline size-5" aria-hidden="true" />
      {t('goLive.connectCloudflare')}{' '}
      <Link to="/domains" className="underline">
        {t('goLive.connectCloudflareAction')}
      </Link>
    </p>
  )
}

export function GoLiveSteps({
  result,
  dns,
  hideOpenLink = false,
  certAction,
}: {
  /** Shown under the certificate step while it is not issued. */
  certAction?: ReactNode
  result: GoLiveResult
  dns?: DomainDnsResult
  /** The caller already shows a primary open-site action for this domain. */
  hideOpenLink?: boolean
}) {
  const { t } = useTranslation('domains')
  const stepText = useStepText()
  const dnsStep = result.steps.find((s) => s.id === 'dns')
  const noProvider = dnsStep?.state === 'manual' && !dnsStep.provider
  const liveUrl = result.url
  // The server reports an unissued certificate as pending, so it counts as
  // stuck only once DNS has arrived.
  const certStep = result.steps.find((s) => s.id === 'certificate')
  const certStuck =
    certStep?.state === 'failed' ||
    (certStep?.state === 'pending' &&
      result.steps.some((s) => s.id === 'propagation' && s.state === 'done'))
  return (
    <div className="space-y-2">
      <ul className="space-y-1.5" aria-live="polite">
        {result.steps.map((step) => (
          <li key={step.id} className="flex items-start gap-2 text-sm">
            <StepIcon state={step.state} />
            <div className="min-w-0 flex-1">
              <p className="font-medium">{t(`goLive.steps.${step.id}`)}</p>
              {stepText(step) ? (
                <p className="break-words text-xs text-muted-foreground">
                  {stepText(step)}
                </p>
              ) : null}
              {step.id === 'dns' && step.record ? (
                <p className="font-mono text-xs text-muted-foreground">
                  {step.record.type} {step.record.name} {step.record.value}
                </p>
              ) : null}
              {step.id === 'certificate' && certStuck && certAction ? (
                <div className="mt-1 flex flex-wrap items-center gap-2">
                  {certAction}
                </div>
              ) : null}
            </div>
            {step.id === 'dns' && step.provider === 'cloudflare' ? (
              <Badge variant="muted">{t('goLive.cloudflareBadge')}</Badge>
            ) : null}
          </li>
        ))}
      </ul>
      {dns?.proxied ? (
        <p className="text-xs text-amber-700 dark:text-amber-400">
          {t('goLive.proxiedWarning')}
        </p>
      ) : null}
      {dns?.dns === 'conflict' ? (
        <p className="text-xs text-destructive">{t('goLive.conflictHint')}</p>
      ) : null}
      {noProvider ? <ConnectProviderPrompt /> : null}
      {result.state === 'live' && liveUrl && !hideOpenLink ? (
        <a
          href={liveUrl}
          target="_blank"
          rel="noopener noreferrer"
          className={buttonVariants({ size: 'sm', variant: 'outline' })}
        >
          <ExternalLinkGlassIcon size="1.4em" />
          {t('goLive.openLive')}
        </a>
      ) : null}
    </div>
  )
}

// Live progress for one domain: polls the go-live status until it settles.
export function GoLivePanel({
  app,
  domain,
  initial,
  dns,
  hideOpenLink,
}: {
  app: string
  domain: string
  initial?: GoLiveResult
  dns?: DomainDnsResult
  hideOpenLink?: boolean
}): ReactNode {
  const { t } = useTranslation('domains')
  const status = useGoLiveStatus(app, domain)
  const result = status.data ?? initial
  if (!result || !Array.isArray(result.steps)) {
    return (
      <p className="text-xs text-muted-foreground">{t('goLive.loading')}</p>
    )
  }
  // A plan has not tried to issue anything yet.
  const tried = result.state === 'pending' || result.state === 'failed'
  return (
    <GoLiveSteps
      result={result}
      dns={dns}
      hideOpenLink={hideOpenLink}
      certAction={
        tried ? (
          <RetryCert
            app={app}
            domain={domain}
            onSettled={() => void status.refetch()}
          />
        ) : undefined
      }
    />
  )
}
