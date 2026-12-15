import { useEffect } from 'react'
import { useDemoInfo } from '@/hooks/useDemo'

/** DemoAnalytics starts demo analytics on every route, including the signed-out login page; it renders nothing. */
export function DemoAnalytics() {
  const info = useDemoInfo()
  useEffect(() => {
    if (info.enabled) {
      void import('@/lib/demoAnalytics').then((m) => m.initDemoAnalytics(info))
    }
  }, [info])
  return null
}
