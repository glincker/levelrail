import { NativeSelect } from '@/components/ui/native-select'
import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { useVolumeGrowCheck } from '../queries/volumeGrow'
import type { AppVolume } from '../types/appDetail'

// Lazy so the charting library stays out of the volumes route chunk.
const AppVolumeSizeChart = lazy(() => import('./AppVolumeSizeChart'))

function bytes(n: number | undefined): string {
  if (n === undefined) return '-'
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let v = n
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i += 1
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

function GrowForm({ appName, volume }: { appName: string; volume: string }) {
  const { t } = useTranslation('backups')
  const [size, setSize] = useState('')
  const check = useVolumeGrowCheck(appName, volume)
  const res = check.data

  return (
    <div className="space-y-3">
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (size.trim()) check.mutate({ size: size.trim() })
        }}
      >
        <Input
          aria-label={t('volumeGrow.size')}
          placeholder={t('volumeGrow.placeholder')}
          className="w-32"
          value={size}
          onChange={(e) => setSize(e.target.value)}
        />
        <Button
          type="submit"
          size="sm"
          disabled={check.isPending || size.trim() === ''}
        >
          {t('volumeGrow.check')}
        </Button>
      </form>
      {check.error ? (
        <p role="alert" className="text-sm text-destructive">
          {check.error.message}
        </p>
      ) : null}
      {res ? (
        <div className="space-y-1 text-sm">
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={res.can_grow ? 'success' : 'destructive'}>
              {res.can_grow ? t('volumeGrow.fits') : t('volumeGrow.noFit')}
            </Badge>
            <span className="text-muted-foreground">
              {t('volumeGrow.used', { value: bytes(res.used_bytes) })}
              {' · '}
              {t('volumeGrow.free', { value: bytes(res.node_free_bytes) })}
              {' · '}
              {t('volumeGrow.growth', { value: bytes(res.growth_bytes) })}
            </span>
          </div>
          {res.reason ? <p>{res.reason}</p> : null}
          <p className="text-xs text-muted-foreground">{res.note}</p>
          <p className="text-xs text-muted-foreground">
            {res.transfer_pointer}
          </p>
        </div>
      ) : null}
    </div>
  )
}

export function AppVolumeGrowSection({
  appName,
  volumes,
  initialVolume = '',
}: {
  appName: string
  volumes: AppVolume[] | null | undefined
  initialVolume?: string
}) {
  const { t } = useTranslation('backups')
  const list = volumes ?? []
  const [picked, setPicked] = useState(initialVolume)
  const current = list.find((v) => v.name === picked) ?? list[0]
  if (!current) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('volumeGrow.title')}</CardTitle>
        {list.length > 1 ? (
          <NativeSelect
            aria-label={t('volumeFiles.volume')}
            className="w-fit"
            value={current.name}
            onChange={(e) => setPicked(e.target.value)}
          >
            {list.map((v) => (
              <option key={v.name} value={v.name}>
                {v.name}
              </option>
            ))}
          </NativeSelect>
        ) : null}
      </CardHeader>
      <CardContent className="grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] lg:items-start">
        <Suspense fallback={<Skeleton className="h-72 w-full" />}>
          <AppVolumeSizeChart
            key={`chart-${current.name}`}
            appName={appName}
            volume={current.name}
          />
        </Suspense>
        <GrowForm
          key={`grow-${current.name}`}
          appName={appName}
          volume={current.name}
        />
      </CardContent>
    </Card>
  )
}

// ref: 5429be18cc6d
