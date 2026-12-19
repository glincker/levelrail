import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import {
  dismissUpdate,
  isDismissed,
  useUpdateDismissed,
} from '@/lib/updateDismiss'
import { useDashboardTemplates } from '@/queries/customDashboards'
import {
  keyOf,
  pickSuggestion,
  useConnectedSources,
} from '@/queries/connectedSources'
import type { DashboardDoc } from '@/types/dashboards'

/** A small dismissible hint to add a pack once the data it needs is connected. */
export function PackSuggestion({
  busy,
  onAdd,
}: {
  busy: boolean
  onAdd: (doc: DashboardDoc) => void
}) {
  const { t } = useTranslation('dashboards')
  const templates = useDashboardTemplates()
  const connected = useConnectedSources()
  const first = pickSuggestion(templates.data ?? [], connected, isDismissed)
  const hidden = useUpdateDismissed(first ? keyOf(first) : '')
  if (!first || hidden) return null
  return (
    <div
      className={cn(
        CARD_SURFACE,
        'flex items-center justify-between gap-2 px-3 py-1.5 text-sm',
      )}
    >
      <span>{t('template.suggest', { name: first.doc.name })}</span>
      <span className="flex items-center gap-1">
        <Button
          size="sm"
          disabled={busy}
          onClick={() => {
            dismissUpdate(keyOf(first))
            onAdd(first.doc)
          }}
        >
          {t('template.suggestAdd')}
        </Button>
        <Button
          size="icon-sm"
          variant="ghost"
          aria-label={t('template.dismiss')}
          onClick={() => {
            dismissUpdate(keyOf(first))
          }}
        >
          <XGlassIcon aria-hidden="true" className="size-4" />
        </Button>
      </span>
    </div>
  )
}
