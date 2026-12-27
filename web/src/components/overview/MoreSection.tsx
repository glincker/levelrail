import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'

/** Rarely edited details, closed so their queries run only once opened. */
export function MoreSection({ children }: { children: ReactNode }) {
  const { t } = useTranslation('appOverview')
  const [open, setOpen] = useState(false)
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium">{t('moreTrigger')}</p>
        <CollapsibleTrigger
          className="w-auto"
          render={<Button type="button" variant="outline" size="sm" />}
        >
          {open ? t('detailsHide') : t('detailsShow')}
        </CollapsibleTrigger>
      </div>
      <CollapsiblePanel>
        <div className="space-y-6 pt-4">{children}</div>
      </CollapsiblePanel>
    </Collapsible>
  )
}
