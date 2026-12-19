import { lazy, Suspense, type ComponentProps } from 'react'
import type { MetricChartCard as MetricChartCardImpl } from './MetricChartCard'
import { loadMetricChartCard } from './metricChartCardLoader'
import { Skeleton } from './ui/skeleton'

type Props = ComponentProps<typeof MetricChartCardImpl>

const MetricChartCard = lazy(loadMetricChartCard)

// recharts is ~80 kB gzip; the fallback matches the card frame so nothing shifts.
export function LazyMetricChartCard(props: Props) {
  return (
    <Suspense
      fallback={
        <section className="rounded-lg border border-border bg-card p-4">
          <h3 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
            {props.title}
          </h3>
          <Skeleton className="mt-2 h-56 w-full" />
        </section>
      }
    >
      <MetricChartCard {...props} />
    </Suspense>
  )
}

// ref: ea47c719f850
