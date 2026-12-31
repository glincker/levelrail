import { TruncatedText } from '@/components/ui/TruncatedText'
import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon, GlobeGlassIcon } from '@thesvg/ui-react'
import { Checkbox } from '@/components/ui/checkbox'
import { useDomainUrl } from '../overview/useAppUrl'
import { cn } from '@/lib/utils'
import { autoHostQueryOptions } from '../../queries/certBudget'
import { previewReasonText } from '../../lib/previewReasons'
import { useInView } from '../../hooks/useInView'
import type { AppListEntry } from '../../types/appDetail'
import { StatusDot } from '../AppRow'
import { AppRowActions } from '../AppRowActions'
import { ManagedByStackTag } from '../stacks/ManagedByStackNotice'
import { PreviewCard } from '../PreviewCard'
import { SkeletonLine } from '../kit'
import { FailureReason } from './AppFailure'
import { AppKindCard } from './AppKindCard'
import { isBackendKind } from '../../lib/appKind'
import { AppLogo } from './AppMetaChips'
import { AsleepStatus } from './AsleepStatus'
import { RolloutPill } from './RolloutPill'
import { isAsleepStatus } from '../../lib/appStatus'
import { LastDeployCell } from './AppMetricCells'
import { useAppRowMetrics } from './useAppRowMetrics'
import { statusText } from '../../lib/statusText'

const CardShare = lazy(() => import('./CardShare'))

const CARD_CLASS =
  'group/card relative flex flex-col overflow-hidden rounded-xl border border-border bg-card shadow-xs transition-shadow focus-within:ring-2 focus-within:ring-ring hover:shadow-md motion-reduce:transition-none'

function PreviewPlaceholder({
  app,
  state,
}: Readonly<{ app: AppListEntry; state?: string }>) {
  const { t } = useTranslation('appRows')
  const reason =
    state === 'failed' ? previewReasonText(app.preview?.reason) : undefined
  let label = t('card.noPreviewYet')
  if (state === 'failed') label = t('card.previewFailed')
  else if (state === 'queued') label = t('card.previewQueued')
  else if (state === 'rendering') label = t('card.previewRendering')
  return (
    <div
      data-testid="card-preview-placeholder"
      className="flex size-full items-center justify-center gap-2 px-3 text-center"
    >
      <AppLogo image={app.image} />
      <span className="text-xs text-muted-foreground">{label}</span>
      {reason ? (
        <TruncatedText
          text={reason}
          className="text-xs text-muted-foreground/80"
        />
      ) : null}
    </div>
  )
}

function Thumb({
  app,
  hasUrl,
}: Readonly<{ app: AppListEntry; hasUrl: boolean }>) {
  const kind = app.app_kind
  if (isBackendKind(kind)) {
    return (
      <div className="relative aspect-[16/7] w-full border-b border-border">
        <AppKindCard app={app} kind={kind} />
      </div>
    )
  }
  return <WebThumb app={app} hasUrl={hasUrl} />
}

function WebThumb({
  app,
  hasUrl,
}: Readonly<{ app: AppListEntry; hasUrl: boolean }>) {
  const { ref, seen } = useInView<HTMLDivElement>()
  const [failedUrl, setFailedUrl] = useState<string | null>(null)
  const [loadedUrl, setLoadedUrl] = useState<string | null>(null)
  const imageUrl = app.preview?.image_url
  const card = app.preview?.card
  // The URL carries the capture version, so the browser cache serves it
  // after the first load of each deploy.
  const state = app.preview?.state
  const rendering = state === 'queued' || state === 'rendering'
  const failed = state === 'failed'
  const showImage =
    !rendering && !failed && seen && !!imageUrl && failedUrl !== imageUrl
  const showCard =
    !rendering &&
    !showImage &&
    !!card &&
    (failed || !imageUrl || failedUrl === imageUrl)
  const showPlaceholder =
    !showImage && !showCard && (hasUrl || rendering || failed)
  // A card with nothing to show keeps a slim strip instead of a 160 px box.
  const slim = showPlaceholder && !imageUrl && !rendering && !failed
  if (!hasUrl && !showImage && !showCard && !rendering && !failed) return null
  return (
    <div
      ref={ref}
      className={cn(
        'relative w-full overflow-hidden border-b border-border bg-muted/40',
        slim ? 'h-10' : 'aspect-[16/7]',
      )}
    >
      {showImage ? (
        <>
          <img
            src={imageUrl}
            alt=""
            width={640}
            height={360}
            loading="lazy"
            decoding="async"
            className="size-full object-cover object-top"
            onLoad={() => setLoadedUrl(imageUrl)}
            onError={() => setFailedUrl(imageUrl)}
          />
          {loadedUrl !== imageUrl ? (
            <div
              className="absolute inset-0"
              aria-hidden="true"
              data-testid="card-thumb-skeleton"
            >
              <SkeletonLine className="h-full rounded-none" />
            </div>
          ) : null}
        </>
      ) : null}
      {showCard ? <PreviewCard appName={app.name} meta={card} /> : null}
      {showPlaceholder ? <PreviewPlaceholder app={app} state={state} /> : null}
    </div>
  )
}

export function AppPreviewCard({
  app,
  isStatic,
  selected,
  onSelect,
}: Readonly<{
  app: AppListEntry
  isStatic: boolean
  selected: boolean
  onSelect: (name: string, checked: boolean) => void
}>) {
  const { t } = useTranslation('appRows')
  const { t: tc } = useTranslation('common')
  useTranslation('statusText', { useSuspense: false })
  const metrics = useAppRowMetrics(app.name)
  const domain = app.domains?.[0]
  const autoHost = useQuery({
    ...autoHostQueryOptions(app.name),
    enabled: !domain,
  })
  const address = domain ?? autoHost.data?.hostname
  const domainUrl = useDomainUrl(Boolean(address))
  const failing = app.status.variant === 'destructive'
  const linkClass =
    "truncate text-sm font-semibold max-sm:min-w-8 max-sm:-my-1.5 max-sm:min-h-8 max-sm:py-1.5 after:absolute after:inset-0 after:content-[''] focus-visible:outline-none"
  return (
    <li
      className={cn(
        CARD_CLASS,
        '[contain-intrinsic-size:auto_18rem] [content-visibility:auto]',
        failing && 'border-destructive/40',
      )}
    >
      <Thumb
        app={app}
        hasUrl={!!(app.domains?.[0] ?? autoHost.data?.hostname)}
      />
      <div className="flex flex-col gap-1.5 p-3">
        <div className="flex items-center gap-2">
          <StatusDot status={app.status} />
          {isStatic ? (
            <TruncatedText
              as={Link}
              tagProps={{ to: '/pages/$name', params: { name: app.name } }}
              text={app.name}
              className={linkClass}
            />
          ) : (
            <TruncatedText
              as={Link}
              tagProps={{ to: '/apps/$name', params: { name: app.name } }}
              text={app.name}
              className={linkClass}
            />
          )}
          <span className="relative z-10 ml-auto flex items-center gap-1">
            <Checkbox
              checked={selected}
              aria-label={tc('appsList.selectApp', { name: app.name })}
              onCheckedChange={(checked) => {
                onSelect(app.name, checked)
              }}
            />
            <AppRowActions app={app} />
          </span>
        </div>
        <div className="flex items-center gap-1 font-mono text-xs text-muted-foreground">
          <GlobeGlassIcon className="size-3.5 shrink-0" aria-hidden="true" />
          <TruncatedText text={address ?? t('card.noDomain')} />
          {address && !isBackendKind(app.app_kind) ? (
            <a
              href={domainUrl(address)}
              target="_blank"
              rel="noreferrer"
              aria-label={tc('appsList.quick.open', { domain: address })}
              className="relative z-10 flex size-6 shrink-0 items-center justify-center rounded-md hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none pointer-coarse:size-11"
            >
              <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
            </a>
          ) : null}
          {address && !isBackendKind(app.app_kind) ? (
            <Suspense fallback={null}>
              <CardShare app={app} address={address} />
            </Suspense>
          ) : null}
        </div>
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          {failing ? (
            <FailureReason
              status={app.status}
              name={app.name}
              isStatic={isStatic}
            />
          ) : isAsleepStatus(app.status) ? (
            <AsleepStatus since={app.sleep?.since} />
          ) : (
            <TruncatedText
              text={
                isStatic
                  ? `${statusText(app.status.label)} · ${t('card.staticSite')}`
                  : statusText(app.status.label)
              }
              className="text-xs text-muted-foreground"
            />
          )}
          <RolloutPill rollout={app.summary?.rollout} />
        </div>
        <ManagedByStackTag stack={app.managed_by_stack} />
        <p className="flex items-center gap-1 text-xs text-muted-foreground">
          <span>{t('card.lastDeploy')}</span>
          <LastDeployCell metrics={metrics} />
        </p>
      </div>
    </li>
  )
}
