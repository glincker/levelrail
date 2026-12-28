import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useOnScreen } from '../../hooks/useOnScreen'
import { ApiError } from '../../lib/apiError'
import { LoadError } from '../LoadError'
import { useKernelEvents } from '../../queries/kernelEvents'

// Kernel faults of one server; hidden when the log is unreadable or clean.
export function KernelEvents({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t, i18n } = useTranslation('kernelEvents')
  const [ref, onScreen] = useOnScreen()
  const { data, error, refetch } = useKernelEvents(nodeId, onScreen)
  if (!data && error) {
    if (error instanceof ApiError && [403, 501].includes(error.status)) {
      return null
    }
    return (
      <section ref={ref} className="rounded-lg border border-border p-4">
        <LoadError
          title={t('title')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data?.available || data.events.length === 0) return null
  const when = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeStyle: 'short',
  })

  return (
    <section ref={ref} className="rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      <ul className="mt-3 divide-y divide-border">
        {data.events.map((e) => (
          <li
            key={`${e.kind}-${e.at}-${e.app ?? e.container ?? e.device ?? e.process}`}
            className="space-y-1 py-2"
          >
            <p className="text-sm">
              <span className="text-tone-danger">{t(`kind.${e.kind}`)}</span>{' '}
              {e.app ? (
                <Link to="/apps/$name" params={{ name: e.app }}>
                  {e.app}
                </Link>
              ) : (
                (e.container ?? e.device ?? e.process)
              )}
            </p>
            <p className="text-xs text-muted-foreground">
              {when.format(new Date(e.at))} · {t('seen', { count: e.count })}
            </p>
            <p className="break-all font-mono text-xs text-muted-foreground">
              {e.message}
            </p>
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: d409e539454f
