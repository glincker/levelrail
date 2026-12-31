import { useTranslation } from 'react-i18next'
import { Card, CardContent } from '@/components/ui/card'
import { Display } from '@/components/ui/typography'
import { CpuGlassIcon, MemoryStickGlassIcon } from '@thesvg/ui-react'
import { InfoTip, SkeletonTile, Sparkline } from '@/components/kit'
import { LoadError } from '../LoadError'
import { formatBytes } from '../../lib/format'
import { usageRatio, type ResourceReading } from './useResourceReading'
import { formatCpuPercent } from '../../lib/cpuAlerts'

function Bar({ ratio, label }: { ratio: number; label: string }) {
  const high = ratio >= 0.9
  return (
    <div
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(ratio * 100)}
      className="mt-2 h-1 overflow-hidden rounded-full bg-muted"
    >
      <div
        className={`h-full rounded-full transition-[width] duration-200 ease-out motion-reduce:transition-none ${high ? 'bg-destructive' : 'bg-primary'}`}
        style={{ width: `${ratio * 100}%` }}
      />
    </div>
  )
}

export function ResourceTile({
  label,
  icon,
  value,
  context,
  ratio,
  series,
  info,
}: {
  label: string
  icon: React.ReactNode
  value: string
  context: string
  ratio: number
  series: number[]
  info: string
}) {
  const { t } = useTranslation('panelCopy')
  return (
    <Card size="sm">
      <CardContent className="px-4">
        <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
          {icon}
          <span>{label}</span>
          <InfoTip label={t('tiles.about', { label })}>{info}</InfoTip>
        </div>
        <Display as="p" size="page" className="mt-1 tabular-nums">
          {value}
        </Display>
        <p className="text-xs text-muted-foreground">{context}</p>
        {series.length > 1 ? (
          <Sparkline
            values={series}
            tone="neutral"
            width="fill"
            height={20}
            ariaLabel={t('tiles.trend', { label })}
          />
        ) : null}
        <Bar ratio={ratio} label={t('tiles.usage', { label })} />
      </CardContent>
    </Card>
  )
}

export function ResourceTiles({ reading }: { reading: ResourceReading }) {
  const { t } = useTranslation('panelCopy')
  if (reading.isPending) {
    return (
      <>
        <SkeletonTile />
        <SkeletonTile />
      </>
    )
  }
  if (reading.isError) {
    return (
      <div className="col-span-full">
        <LoadError error={reading.error} onRetry={() => reading.refetch?.()} />
      </div>
    )
  }
  const { cpuNow, memNow, memLimit, cores } = reading
  const cpuRatio = usageRatio(cpuNow, cores > 0 ? cores * 100 : 100)

  return (
    <>
      <ResourceTile
        label={t('tiles.cpu')}
        icon={<CpuGlassIcon className="size-5" />}
        value={cpuNow === null ? t('tiles.na') : formatCpuPercent(cpuNow)}
        context={
          cores > 0 ? t('tiles.cpuLimit', { cores }) : t('tiles.noCpuLimit')
        }
        ratio={cpuRatio}
        series={reading.cpuSeries}
        info={t('tiles.cpuInfo')}
      />
      <ResourceTile
        label={t('tiles.memory')}
        icon={<MemoryStickGlassIcon className="size-5" />}
        value={memNow === null ? t('tiles.na') : formatBytes(memNow)}
        context={
          memLimit > 0
            ? t('tiles.memLimit', { limit: formatBytes(memLimit) })
            : t('tiles.noMemLimit')
        }
        ratio={usageRatio(memNow, memLimit)}
        series={reading.memSeries}
        info={t('tiles.memInfo')}
      />
    </>
  )
}
