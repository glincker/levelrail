import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { formatMetricValue } from '../lib/metricChart'
import { chartSeries } from '../lib/chartPalette'
import {
  SIZE_RANGES,
  useVolumeSizeHistory,
  type SizeRange,
} from '../queries/volumeSizeHistory'
import { useChartNoteMarkers } from '../queries/chartNotes'
import { LazyMetricChartCard as MetricChartCard } from './LazyMetricChartCard'
import { SegmentedControl } from './ui/segmented-control'

export default function AppVolumeSizeChart({
  appName,
  volume,
}: {
  appName: string
  volume: string
}) {
  const { t } = useTranslation('backups')
  const [range, setRange] = useState<SizeRange>('7d')
  const { data, isLoading, error } = useVolumeSizeHistory(
    appName,
    volume,
    range,
  )
  const markers = useChartNoteMarkers(appName, data)
  const rows = (data?.points ?? []).map((p) => ({
    t: Date.parse(p.at),
    primary: p.used_bytes,
  }))
  const first = rows[0]
  const last = rows[rows.length - 1]
  const delta = first && last && rows.length > 1 && last.primary - first.primary

  return (
    <div className="min-w-0 space-y-2">
      <SegmentedControl
        aria-label={t('volumeGrow.range')}
        value={range}
        onValueChange={setRange}
        options={(Object.keys(SIZE_RANGES) as SizeRange[]).map((r) => ({
          value: r,
          label: r,
        }))}
      />
      <MetricChartCard
        title={t('volumeGrow.chart')}
        subtitle={
          typeof delta === 'number'
            ? t(delta < 0 ? 'volumeGrow.shrank' : 'volumeGrow.grew', {
                value: formatMetricValue('bytes', Math.abs(delta)),
              })
            : undefined
        }
        unit="bytes"
        primaryLabel={t('volumeGrow.usedLabel')}
        primaryColor={chartSeries[0]}
        rows={rows}
        markers={markers}
        range={data ?? { from: new Date(0), to: new Date(0) }}
        isLoading={isLoading}
        error={error}
      />
    </div>
  )
}

// ref: 252fbac0e7c4
