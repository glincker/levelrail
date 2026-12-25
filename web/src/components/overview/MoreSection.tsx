import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronRightGlassIcon } from '@thesvg/ui-react'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'

/** Rarely edited details, collapsed so their queries run only once opened. */
export function MoreSection({ children }: { children: ReactNode }) {
  const { t } = useTranslation('appOverview')
  return (
    <Collapsible>
      <CollapsibleTrigger className="group flex items-center gap-2 py-1 text-sm font-medium">
        <ChevronRightGlassIcon
          className="size-5 transition-transform group-data-[panel-open]:rotate-90 motion-reduce:transition-none"
          aria-hidden="true"
        />
        {t('moreTrigger')}
      </CollapsibleTrigger>
      <CollapsiblePanel>
        <div className="space-y-6 pt-4">{children}</div>
      </CollapsiblePanel>
    </Collapsible>
  )
}
