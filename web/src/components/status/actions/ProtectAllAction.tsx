import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useBackupCoverage } from '@/queries/backupCoverage'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

const ProtectAllDialog = lazy(() =>
  import('@/components/backups/ProtectAllDialog').then((m) => ({
    default: m.ProtectAllDialog,
  })),
)

export function ProtectAllAction() {
  const { t } = useTranslation('statusFix')
  const refresh = useRefreshFeed()
  const allowed = useAbilities().can('write:sensitive')
  const [open, setOpen] = useState(false)
  // Coverage is only read once the button is used.
  const [seen, setSeen] = useState(false)
  const coverage = useBackupCoverage(seen)
  if (!allowed) return null
  return (
    <>
      <Button
        size="sm"
        disabled={open && coverage.isFetching && !coverage.data}
        onClick={() => {
          setSeen(true)
          setOpen(true)
        }}
      >
        {t('protect.button')}
      </Button>
      <ActionError error={coverage.error} />
      {coverage.data && seen ? (
        <Suspense fallback={null}>
          <ProtectAllDialog
            open={open}
            onOpenChange={(next) => {
              setOpen(next)
              if (!next) refresh()
            }}
            targets={coverage.data.targets}
            defaults={coverage.data.defaults}
            scratchCount={coverage.data.summary.scratch}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: cd9520881a27
