import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FixAction } from '@/components/fixit/FixAction'
import { Button } from '@/components/ui/button'
import { useFixForCheck } from '@/queries/fixit'
import { useRefreshFeed } from './useRefreshFeed'

export function AddSwapAction() {
  const { t } = useTranslation('statusFix')
  const fix = useFixForCheck('host_swap')
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  if (!fix) return null
  return (
    <>
      <Button
        size="sm"
        aria-expanded={open}
        onClick={() => {
          setOpen(!open)
        }}
      >
        {t('swap.button')}
      </Button>
      {open ? (
        <div className="w-full">
          <FixAction fix={fix} onResult={refresh} />
        </div>
      ) : null}
    </>
  )
}

// ref: 779bfb024dd9
