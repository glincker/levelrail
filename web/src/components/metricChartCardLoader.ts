// One shared loader so a hover or focus preload and the lazy render hit the same chunk.
export const loadMetricChartCard = () =>
  import('./MetricChartCard').then((m) => ({ default: m.MetricChartCard }))

// Call on hover or focus of whatever reveals a chart so recharts is warm by click time.
export function preloadMetricChartCard(): void {
  void loadMetricChartCard()
}

// ref: 74fcd18a85ee
