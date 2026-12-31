import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ImageGlassIcon, RefreshCwGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { SkeletonLine, StatusPill } from './kit'
import { previewReasonText } from '../lib/previewReasons'
import { PreviewCard } from './PreviewCard'
import type { PreviewSource } from '../types/preview'
import {
  useCapturePreview,
  usePreviewHistory,
  usePreviewStatus,
  useRefreshWhenCaptureEnds,
} from '../queries/preview'

export interface DeployPreviewThumbProps {
  appName: string
  deploymentId: string
  /** preview_image_url from the deploy history response, if the caller has it. */
  imageUrl?: string
  /** Short commit SHA shown on the text card, when the caller has it. */
  commitSha?: string
  /** Offer a Recapture action; only meaningful for the release now serving. */
  canRecapture?: boolean
  size?: 'sm' | 'md'
  /** Render nothing while this deployment has no preview and previews are off. */
  hideWhenEmpty?: boolean
  className?: string
}

function sourceLabelKey(source: PreviewSource) {
  switch (source) {
    case 'screenshot':
      return 'previewThumb.source.screenshot' as const
    case 'og_image':
      return 'previewThumb.source.siteImage' as const
    case 'card':
      return 'previewThumb.source.card' as const
  }
}

const WIDTH: Record<NonNullable<DeployPreviewThumbProps['size']>, string> = {
  sm: 'w-28',
  md: 'w-64',
}

export function DeployPreviewThumb({
  appName,
  deploymentId,
  imageUrl,
  commitSha,
  canRecapture = false,
  size = 'sm',
  hideWhenEmpty = false,
  className,
}: DeployPreviewThumbProps) {
  const { t } = useTranslation('deploys')
  const history = usePreviewHistory(appName)
  const status = usePreviewStatus(appName)
  const capture = useCapturePreview(appName)
  const [failedSrc, setFailedSrc] = useState<string | null>(null)
  const [loadedSrc, setLoadedSrc] = useState<string | null>(null)
  useRefreshWhenCaptureEnds(appName, status.data?.capturing)

  const record = history.data?.find((r) => r.deployment_id === deploymentId)
  const src = record?.image_url ?? imageUrl
  const canShow = src !== undefined && src !== failedSrc
  const isCard = record?.status === 'ok' && record.source === 'card'
  const sourceLabel =
    record?.status === 'ok' && (canShow || isCard)
      ? t(sourceLabelKey(record.source))
      : undefined
  const previewsOn = status.data?.enabled === true && status.data.server_enabled
  const capturing =
    canRecapture && (status.data?.capturing === true || capture.isPending)

  if (
    !canShow &&
    !record &&
    hideWhenEmpty &&
    !previewsOn &&
    !history.isPending
  ) {
    return null
  }

  function recapture() {
    capture.mutate(undefined, {
      onError: (error) =>
        toast.add({
          title: t('previewThumb.captureFailed'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  const loading = history.isPending && !canShow
  const imageLoaded = canShow && loadedSrc === src

  return (
    <div
      className={cn('flex shrink-0 flex-col gap-1.5', WIDTH[size], className)}
    >
      <div className="relative aspect-[8/5] overflow-hidden rounded-md border border-border bg-muted">
        {canShow ? (
          <img
            src={src}
            alt={t('previewThumb.alt', { id: deploymentId })}
            loading="lazy"
            decoding="async"
            className="size-full object-cover object-top"
            onLoad={() => setLoadedSrc(src)}
            onError={() => setFailedSrc(src)}
          />
        ) : null}
        {loading || (canShow && !imageLoaded) || capturing ? (
          <div className="absolute inset-0" aria-hidden="true">
            <SkeletonLine className="h-full rounded-none" />
          </div>
        ) : null}
        {isCard && !capturing ? (
          <PreviewCard
            appName={appName}
            meta={record?.meta}
            commitSha={commitSha}
          />
        ) : null}
        {sourceLabel ? (
          <span className="absolute bottom-1 left-1 rounded bg-background/80 px-1.5 py-0.5 text-xs font-medium text-foreground">
            {sourceLabel}
          </span>
        ) : null}
        {!canShow && !isCard && !loading && !capturing ? (
          <div className="absolute inset-0 flex items-center justify-center">
            <ImageGlassIcon
              className="size-6 text-muted-foreground"
              aria-hidden="true"
            />
          </div>
        ) : null}
      </div>
      {!canShow && !isCard && !loading && !capturing && record ? (
        <div className="flex flex-col items-start gap-1">
          <StatusPill
            tone="neutral"
            size="sm"
            label={t('previewThumb.noPreview')}
          />
          <p className="line-clamp-3 text-xs leading-snug text-muted-foreground">
            {previewReasonText(record.reason)}
          </p>
        </div>
      ) : null}
      {canRecapture && previewsOn ? (
        <Button
          variant="outline"
          size="sm"
          onClick={recapture}
          disabled={capturing}
        >
          <RefreshCwGlassIcon
            className={cn(
              'size-5',
              capturing && 'animate-spin motion-reduce:animate-none',
            )}
            data-icon="inline-start"
          />
          {capturing
            ? t('previewThumb.capturing')
            : t('previewThumb.recapture')}
        </Button>
      ) : null}
    </div>
  )
}
