import { useTranslation } from 'react-i18next'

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
      <div
        aria-hidden="true"
        className="size-8 animate-spin rounded-full border-2 border-border border-t-foreground motion-reduce:animate-none"
      />
    </div>
  )
}
