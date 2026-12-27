import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useUsageSettings } from '../../queries/usage'
import { UsageSettingsDialog } from '../usage/UsageSettingsDialog'

/** Opens the price form in place; hidden for roles that cannot read it. */
export function SetServerPrices() {
  const { t } = useTranslation('costs')
  const { data } = useUsageSettings()
  const [open, setOpen] = useState(false)
  if (!data) return null
  return (
    <>
      <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
        {t('servers.setPrices')}
      </Button>
      {open ? (
        <UsageSettingsDialog open onOpenChange={setOpen} data={data} />
      ) : null}
    </>
  )
}

// ref: 0036cc7555de
