import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { ChartAlertSnapshot } from './ChartAlertDialog'

const Dialog = lazy(() =>
  import('./ChartAlertDialog').then((m) => ({ default: m.ChartAlertDialog })),
)

/** "Alert me" beside a chart. The dialog gets the readings shown at click time. */
export function ChartAlertButton({
  chartTitle,
  disabled,
  snapshot,
}: {
  chartTitle: string
  disabled?: boolean
  snapshot: ChartAlertSnapshot
}) {
  const { t } = useTranslation('observability')
  const [opened, setOpened] = useState<ChartAlertSnapshot | null>(null)
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        disabled={disabled}
        aria-label={t('chartAlert.buttonFor', { chart: chartTitle })}
        onClick={() => setOpened(snapshot)}
      >
        <BellGlassIcon size="1.4em" aria-hidden="true" />
        {t('chartAlert.button')}
      </Button>
      {opened ? (
        <Suspense fallback={null}>
          <Dialog snapshot={opened} onClose={() => setOpened(null)} />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 843681aab2a4
