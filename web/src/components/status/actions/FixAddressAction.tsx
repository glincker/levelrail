import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import FixAddressDialog from '@/components/addresses/FixAddressDialog'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useAppAddresses, type AddressFinding } from '@/queries/appAddresses'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function FixAddressAction({ feed }: FixActionProps) {
  const allowed = useAbilities().can('write')
  if (!allowed) return null
  return (
    <Fix
      app={feed.params?.app ?? feed.subject}
      id={feed.id.slice(feed.kind.length + 1)}
    />
  )
}

function Fix({ app, id }: { app: string; id: string }) {
  const { t } = useTranslation('statusFix')
  const { data } = useAppAddresses({ app })
  const refresh = useRefreshFeed()
  // Held in state: a fixed finding leaves the list while the dialog still works.
  const [open, setOpen] = useState<AddressFinding | null>(null)
  const finding = data?.findings.find((f) => f.id === id && f.fixable)
  return (
    <>
      {finding ? (
        <Button
          size="sm"
          writeAction
          aria-label={t('address.label', { name: app })}
          onClick={() => {
            setOpen(finding)
          }}
        >
          {t('address.button')}
        </Button>
      ) : null}
      {open ? (
        <FixAddressDialog
          finding={open}
          onClose={() => {
            setOpen(null)
            refresh()
          }}
        />
      ) : null}
    </>
  )
}

// ref: ec6552ecd569
