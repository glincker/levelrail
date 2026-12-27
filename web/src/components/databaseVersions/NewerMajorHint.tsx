import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

/** A newer major the registry has but the upgrade catalog does not pick on its own. */
export function NewerMajorHint({
  version,
  onUse,
}: {
  version: string
  onUse: (version: string) => void
}) {
  const { t } = useTranslation('databases')
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      <span>{t('latestVersion.skippedNewer', { version })}</span>
      <Button
        type="button"
        variant="outline"
        size="xs"
        onClick={() => {
          onUse(version)
        }}
      >
        {t('latestVersion.useIt')}
      </Button>
    </div>
  )
}

// ref: 6c511483270b
