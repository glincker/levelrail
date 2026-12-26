import { Children, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'

/** Addresses most people never need, behind a button that says how many. */
export function ReachAdvanced({
  defaultOpen,
  children,
}: {
  defaultOpen: boolean
  children: React.ReactNode
}) {
  const { t } = useTranslation('appAccess')
  const [open, setOpen] = useState(defaultOpen)
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <div className="flex flex-wrap items-center justify-between gap-2 py-2">
        <div className="min-w-0">
          <p className="text-sm font-medium">{t('advanced.title')}</p>
          <p className="text-xs text-muted-foreground">{t('advanced.hint')}</p>
        </div>
        <CollapsibleTrigger
          className="w-auto"
          render={<Button type="button" variant="outline" size="sm" />}
        >
          {open
            ? t('advanced.hide')
            : t('advanced.show', { count: Children.toArray(children).length })}
        </CollapsibleTrigger>
      </div>
      <CollapsiblePanel>
        <ul className="divide-y divide-border">{children}</ul>
      </CollapsiblePanel>
    </Collapsible>
  )
}
