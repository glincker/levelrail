import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CollationRebuildDialog } from '@/components/databaseCollation/CollationRebuildDialog'
import { Button } from '@/components/ui/button'
import { useCollationCheck } from '@/queries/databaseCollation'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RebuildIndexesAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const database = feed.params?.database ?? feed.subject
  const check = useCollationCheck(database)
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  const allowed = check.data?.can_rebuild && check.data.may_act
  return (
    <>
      {allowed ? (
        <Button
          size="sm"
          writeAction
          aria-label={t('indexes.label', { name: database })}
          onClick={() => {
            setOpen(true)
          }}
        >
          {t('indexes.button')}
        </Button>
      ) : null}
      {open && check.data ? (
        <CollationRebuildDialog
          check={check.data}
          reload={() => check.refetch()}
          onClose={() => {
            setOpen(false)
            refresh()
          }}
        />
      ) : null}
    </>
  )
}

// ref: cc2131644400
