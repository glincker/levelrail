import { useTranslation } from 'react-i18next'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'

// Same markup as the static splash in index.html, so boot never changes shape.
export function RootFallback() {
  const { t } = useTranslation('common', { useSuspense: false })
  return (
    <div
      role="status"
      aria-busy="true"
      aria-label={t('pageLoading.label', 'Loading')}
      className="flex min-h-svh items-center justify-center bg-background"
    >
      <LevelrailLoader size="page" decorative />
    </div>
  )
}
