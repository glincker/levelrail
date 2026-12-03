import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'

const ProxyChoicesBody = lazy(() => import('./ProxyChoicesBody'))

// Read-only comparison, closed until asked so it never competes with the picker.
export function ProxyChoices() {
  const { t } = useTranslation('ipAccess')
  return (
    <Collapsible className="min-w-0 rounded-lg border border-border px-4 py-3">
      <CollapsibleTrigger className="group flex items-center justify-between gap-3 rounded focus-visible:ring-2 focus-visible:ring-ring">
        <span className="min-w-0">
          <span className="block text-sm font-medium text-foreground">
            {t('proxyChoices.title')}
          </span>
          <span className="block text-xs text-muted-foreground">
            {t('proxyChoices.description')}
          </span>
        </span>
        <ChevronDownGlassIcon
          className="size-4 shrink-0 group-data-panel-open:rotate-180"
          aria-hidden="true"
        />
      </CollapsibleTrigger>
      <CollapsiblePanel>
        <Suspense fallback={null}>
          <ProxyChoicesBody />
        </Suspense>
      </CollapsiblePanel>
    </Collapsible>
  )
}

// ref: a2ced11adf49
