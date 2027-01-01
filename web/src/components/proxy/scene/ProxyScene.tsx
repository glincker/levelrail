// Loads the 3D scene on demand and shows the flat map when it cannot run.
import { lazy, Suspense, useState } from 'react'
import { ErrorBoundary } from '@/components/ErrorBoundary'
import { TrafficMap } from '../TrafficMap'
import type { ProxyStageProps } from './ProxyStage'

const ProxyStage = lazy(() => import('./ProxyStage'))

export function ProxyScene(props: ProxyStageProps) {
  const [failed, setFailed] = useState(
    () => typeof WebGL2RenderingContext === 'undefined',
  )
  const flat = <TrafficMap {...props} />
  if (failed) return flat
  return (
    <ErrorBoundary fallback={() => flat}>
      <Suspense fallback={<div className="size-full min-h-56" />}>
        <ProxyStage {...props} onFail={() => setFailed(true)} />
      </Suspense>
    </ErrorBoundary>
  )
}

// ref: 33bd7f2fe2da
