import { useTranslation } from 'react-i18next'
import { SlowLoadHint } from './slow-load-hint'
import { SkeletonLine, SkeletonTile } from '@/components/kit/Skeleton'

// The one pending shape (heading, tiles, panel), shared with the dashboard so nothing jumps.
export function PageBody() {
  return (
    <div className="space-y-8" aria-hidden="true">
      <SkeletonLine width={260} className="h-6" />
      <div className="grid grid-cols-[repeat(auto-fit,minmax(10rem,1fr))] gap-3">
        {Array.from({ length: 5 }, (_, i) => (
          <SkeletonTile key={i} />
        ))}
      </div>
      <SkeletonTile className="h-40" />
    </div>
  )
}

// Route pendingComponent fallback inside the app shell: only the body, since
// the sidebar and top bar are already on screen.
export function PageSpinner() {
  const { t } = useTranslation('common')
  return (
    <div className="space-y-4">
      <div role="status" aria-busy="true" aria-label={t('pageLoading.label')}>
        <PageBody />
      </div>
      <SlowLoadHint />
    </div>
  )
}
