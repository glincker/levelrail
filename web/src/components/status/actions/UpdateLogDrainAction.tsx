import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import type { FixActionProps } from './shared'

const UpdateLogDrainDialog = lazy(() =>
  import('./UpdateLogDrainDialog').then((m) => ({
    default: m.UpdateLogDrainDialog,
  })),
)

export function UpdateLogDrainAction({ feed }: FixActionProps) {
  const { can } = useAbilities()
  const { t } = useTranslation('statusFix')
  const [open, setOpen] = useState(false)
  const app = feed.subject
  if (!can('write:sensitive')) return null
  return (
    <>
      <Button
        size="sm"
        aria-label={t('drainCredential.label', { name: app })}
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('drainCredential.button')}
      </Button>
      {open ? (
        <Suspense fallback={null}>
          <UpdateLogDrainDialog
            app={app}
            onClose={() => {
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 46b5b64a334a
