import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  useVisualCompare,
  type VisualCompare,
  type VisualCompareSide,
} from '../../queries/visualCompare'
import { ApiError } from '../../lib/apiError'
import { previewReasonText } from '../../lib/previewReasons'
import { ComparePicture, type PictureSize } from './ComparePicture'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDateTime } from '@/lib/formatDate'

type View = 'slider' | 'side'

// Used only when a stored record carries no size.
const FALLBACK_SIZE: PictureSize = { width: 640, height: 400 }

function sizeOf(side: VisualCompareSide): PictureSize {
  return side.width && side.height
    ? { width: side.width, height: side.height }
    : FALLBACK_SIZE
}

// The compared picture is as narrow as the narrower side and as tall as the
// taller one, which is what the area fractions refer to.
function sharedSize(from: PictureSize, to: PictureSize): PictureSize {
  const width = Math.min(from.width, to.width)
  const scaled = (s: PictureSize) => Math.round((s.height * width) / s.width)
  return { width, height: Math.max(scaled(from), scaled(to)) }
}

export default function VisualCompareCard({
  appName,
  from,
  to,
}: {
  appName: string
  from: string
  to?: string
}) {
  const { t } = useTranslation('visualCompare')
  const query = useVisualCompare(appName, from, to)
  // Pictures are switched off on this server: there is nothing to explain here.
  if (query.error instanceof ApiError && query.error.status === 501) return null

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <CardTitle>{t('title')}</CardTitle>
        {query.data ? <Verdict data={query.data} /> : null}
      </CardHeader>
      <CardContent className="space-y-3">
        {query.isPending ? (
          <Skeleton className="h-64 w-full" aria-label={t('loading')} />
        ) : query.isError ? (
          <div className="flex flex-wrap items-center gap-2">
            <p className="text-sm text-destructive">{t('failed')}</p>
            <Button
              variant="outline"
              size="sm"
              onClick={() => void query.refetch()}
            >
              {t('retry')}
            </Button>
          </div>
        ) : (
          <Pictures data={query.data} />
        )}
      </CardContent>
    </Card>
  )
}

function Verdict({ data }: { data: VisualCompare }) {
  const { t } = useTranslation('visualCompare')
  if (data.state !== 'ok') return null
  return (
    <Badge variant="outline">
      {data.changed
        ? t('changed', { percent: data.changed_percent })
        : t('unchanged')}
    </Badge>
  )
}

function Pictures({ data }: { data: VisualCompare }) {
  const { t } = useTranslation('visualCompare')
  const [view, setView] = useState<View>('slider')
  const [split, setSplit] = useState(50)
  const { from, to, areas } = data

  if (data.state !== 'ok' || !from.image_url || !to.image_url) {
    return (
      <>
        <p className="text-sm text-muted-foreground">
          {t(data.state === 'not_comparable' ? 'notComparable' : 'noPicture')}
        </p>
        <div className="grid gap-3 sm:grid-cols-2">
          <SidePicture side={from} label={t('before')} />
          <SidePicture side={to} label={t('after')} />
        </div>
      </>
    )
  }

  const size = sharedSize(sizeOf(from), sizeOf(to))
  return (
    <>
      <SegmentedControl<View>
        aria-label={t('view')}
        value={view}
        onValueChange={setView}
        options={[
          { value: 'slider', label: t('slider') },
          { value: 'side', label: t('sideBySide') },
        ]}
      />
      {view === 'slider' ? (
        <div className="space-y-2">
          <ComparePicture
            size={size}
            src={from.image_url}
            overSrc={to.image_url}
            split={split}
            areas={areas}
            label={t('sliderAlt')}
          />
          <div className="flex items-center gap-3 text-xs text-muted-foreground">
            <span>{t('before')}</span>
            <input
              type="range"
              min={0}
              max={100}
              value={split}
              onChange={(e) => setSplit(Number(e.target.value))}
              aria-label={t('divider')}
              className="h-6 min-w-0 flex-1 accent-primary"
            />
            <span>{t('after')}</span>
          </div>
        </div>
      ) : (
        <div className="grid gap-3 sm:grid-cols-2">
          <SidePicture side={from} label={t('before')} size={size} />
          <SidePicture side={to} label={t('after')} size={size} areas={areas} />
        </div>
      )}
      <p className="text-xs text-muted-foreground">{t('hint')}</p>
    </>
  )
}

function SidePicture({
  side,
  label,
  size,
  areas = [],
}: {
  side: VisualCompareSide
  label: string
  size?: PictureSize
  areas?: VisualCompare['areas']
}) {
  return (
    <figure className="min-w-0 space-y-1.5">
      <figcaption className="text-xs text-muted-foreground">
        {label}
        {side.captured_at
          ? ` · ${formatDateTime(new Date(side.captured_at))}`
          : ''}
      </figcaption>
      {side.image_url ? (
        <ComparePicture
          size={size ?? sizeOf(side)}
          src={side.image_url}
          areas={areas}
          label={label}
        />
      ) : (
        <p className="rounded-lg border border-dashed border-border p-4 text-sm text-muted-foreground">
          {previewReasonText(side.reason)}
        </p>
      )}
    </figure>
  )
}
