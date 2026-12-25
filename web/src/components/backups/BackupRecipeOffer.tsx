import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useVolumeBackupPolicy } from '../../queries/backupProtection'
import { VolumePolicyDialog } from './VolumePolicyDialog'

/** Points at a recipe that is not in use yet, next to the volume's schedule. */
export function BackupRecipeOffer({
  app,
  volume,
}: {
  app: string
  volume: string
}) {
  const { t } = useTranslation('backups')
  const [open, setOpen] = useState(false)
  // Advice only: while loading or on an error the schedule form stands on its own.
  const recipe = useVolumeBackupPolicy(app, volume, true).data?.recipe
  if (!open && recipe?.state !== 'available') return null

  return (
    <>
      {recipe?.state === 'available' ? (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border px-3 py-2">
          <p className="text-sm">
            {t('recipe.offer', { template: recipe.template_name })}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setOpen(true)
            }}
          >
            {t('recipe.review')}
          </Button>
        </div>
      ) : null}
      <VolumePolicyDialog
        app={app}
        volume={volume}
        open={open}
        onOpenChange={setOpen}
      />
    </>
  )
}

// ref: 4d5edba201ba
