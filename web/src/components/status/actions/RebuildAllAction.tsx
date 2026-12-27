import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BulkDialog } from '@/components/apps/BulkActionsBar'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function RebuildAllAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const refresh = useRefreshFeed()
  // Held apart from the feed so a refetch cannot change the list mid dialog.
  const [open, setOpen] = useState<string[] | null>(null)
  const allowed = useAbilities().can('deploy')
  const names = feed.params?.apps?.split(',').filter(Boolean) ?? []
  if (!allowed || (names.length === 0 && !open)) return null
  return (
    <>
      <Button
        size="sm"
        onClick={() => {
          setOpen(names)
        }}
      >
        {t('rebuild.button')}
      </Button>
      {open ? (
        <BulkDialog
          action="rebuild-base-image"
          value=""
          names={open}
          onClose={() => {
            setOpen(null)
            refresh()
          }}
        />
      ) : null}
    </>
  )
}

// ref: 448734e36881
