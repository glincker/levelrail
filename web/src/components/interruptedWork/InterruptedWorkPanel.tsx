import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  useInterruptedList,
  useInterruptedWork,
} from '../../queries/interruptedWork'
import { whatHappened } from './interruptedText'

const InterruptedWorkDialog = lazy(() => import('./InterruptedWorkDialog'))

/** Moves and restores a restart cut off, of one app or of all. Nothing is shown when there are none. */
export default function InterruptedWorkPanel({
  appName,
}: {
  appName?: string
}) {
  const { t } = useTranslation('interruptedWork')
  const list = useInterruptedList(appName === undefined)
  const one = useInterruptedWork(appName ?? '', appName !== undefined)
  const [deciding, setDeciding] = useState<string | null>(null)
  const query = appName === undefined ? list : one
  const items = query.data?.items ?? []

  // The overview must not read as an all clear when it could not be loaded.
  if (appName === undefined && list.isError) {
    return (
      <p role="alert" className="text-sm text-muted-foreground">
        {t('panel.notRead')}
      </p>
    )
  }

  const dialog = deciding ? (
    <Suspense fallback={null}>
      <InterruptedWorkDialog app={deciding} onClose={() => setDeciding(null)} />
    </Suspense>
  ) : null
  if (items.length === 0) return dialog

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <TriangleAlertGlassIcon
            aria-hidden="true"
            className="size-5 text-tone-warning"
          />
          {t('panel.title')}
        </CardTitle>
        <CardDescription>{t('panel.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        <ul className="divide-y divide-border">
          {items.map((item) => (
            <li
              key={item.id}
              className="flex flex-wrap items-center gap-3 py-3 first:pt-0 last:pb-0"
            >
              <p className="min-w-0 flex-1 basis-64 break-words text-sm">
                {whatHappened(t, item)}
              </p>
              <Button
                type="button"
                size="sm"
                aria-label={t('panel.decideFor', { app: item.app })}
                onClick={() => setDeciding(item.app)}
              >
                {t('panel.decide')}
              </Button>
            </li>
          ))}
        </ul>
        {dialog}
      </CardContent>
    </Card>
  )
}

// ref: a63e4ed49dba
