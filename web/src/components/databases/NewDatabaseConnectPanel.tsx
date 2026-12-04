import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CodeGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import type { DatabaseResource } from '../../types/databaseDetail'
import { CONNECT_MODE_ICONS } from './connectIcons'

const ConnectDialog = lazy(() =>
  import('./ConnectDialog').then((m) => ({ default: m.ConnectDialog })),
)

function jumpTo(id: string) {
  const el = document.getElementById(id)
  if (!el) return
  const reduce = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  el.scrollIntoView({ behavior: reduce ? 'auto' : 'smooth', block: 'start' })
  el.querySelector<HTMLElement>('button, a[href], [tabindex]')?.focus({
    preventScroll: true,
  })
}

/** One-time shortcuts after creation; they point at the existing cards. */
export function NewDatabaseConnectPanel({
  database,
  onDismiss,
}: {
  database: DatabaseResource
  onDismiss: () => void
}) {
  const { t } = useTranslation('createFrom')
  const [dialog, setDialog] = useState(false)
  const choices = [
    {
      key: 'app',
      icon: CONNECT_MODE_ICONS.internal,
      run: () => {
        jumpTo('connect-app')
      },
    },
    {
      key: 'computer',
      icon: CONNECT_MODE_ICONS.host,
      run: () => {
        setDialog(true)
      },
    },
    {
      key: 'code',
      icon: CodeGlassIcon,
      run: () => {
        jumpTo('connection')
      },
    },
  ] as const
  return (
    <section
      aria-labelledby="new-database-connect"
      className="rounded-xl border border-primary/40 bg-card p-3 shadow-sm"
    >
      <div className="flex items-start justify-between gap-2">
        <h2 id="new-database-connect" className="text-sm font-semibold">
          {t('connect.title', { name: database.name })}
        </h2>
        <Button
          type="button"
          size="icon-xs"
          variant="ghost"
          aria-label={t('connect.dismiss')}
          onClick={onDismiss}
        >
          <XGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
      </div>
      <ul className="mt-2 grid gap-2 sm:grid-cols-3">
        {choices.map(({ key, icon: Icon, run }) => (
          <li key={key} className="min-w-0">
            <button
              type="button"
              onClick={run}
              className="flex size-full items-center gap-3 rounded-lg border border-border px-3 py-2 text-left hover:border-primary/50 focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none"
            >
              <Icon
                className="size-5 shrink-0 text-primary"
                aria-hidden="true"
              />
              <span className="min-w-0">
                <span className="block text-sm font-medium">
                  {t(`connect.${key}`)}
                </span>
                <span className="block text-xs text-muted-foreground">
                  {t(`connect.${key}Hint`)}
                </span>
              </span>
            </button>
          </li>
        ))}
      </ul>
      {dialog ? (
        <Suspense fallback={null}>
          <ConnectDialog
            database={database}
            open={dialog}
            onOpenChange={setDialog}
          />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: 5c453ebf0226
