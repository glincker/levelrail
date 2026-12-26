import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useAbilities } from '../../hooks/useAbilities'
import { useFleetPendingChanges } from '../../queries/appsBulk'
import { BulkDialog } from './BulkActionsBar'

/** PendingChangesBanner offers one restart for every app with saved changes waiting. */
export function PendingChangesBanner({ canAct }: { canAct: boolean }) {
  const { t } = useTranslation('appPendingFleet')
  const { data } = useFleetPendingChanges()
  const [open, setOpen] = useState<string[] | null>(null)
  const names = data?.map((a) => a.name) ?? []
  const { role, can } = useAbilities()
  // The bulk route needs write on top of deploy; say so instead of a 403.
  const needsWrite = role !== null && !can('write')

  return (
    <>
      {names.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-border px-3 py-2 text-sm">
          <RefreshCwGlassIcon
            className="size-5 shrink-0 text-tone-warning"
            aria-hidden="true"
          />
          <span>{t('banner.title', { count: names.length })}</span>
          <TruncatedText
            as="span"
            text={names.join(', ')}
            className="min-w-0 flex-1 basis-40 text-muted-foreground"
          />
          <Button
            type="button"
            size="sm"
            disabled={!canAct || needsWrite}
            onClick={() => {
              setOpen(names)
            }}
          >
            {t('banner.action')}
          </Button>
          {needsWrite ? (
            <p className="w-full text-xs text-muted-foreground">
              {t('banner.needsWrite')}
            </p>
          ) : null}
        </div>
      ) : null}
      {open ? (
        <BulkDialog
          action="apply-pending"
          value=""
          names={open}
          onClose={() => {
            setOpen(null)
          }}
        />
      ) : null}
    </>
  )
}

// ref: bcb9e211b427
