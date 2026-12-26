import type { ReactNode } from 'react'
import { Link, useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { logsAround } from '../lib/observabilitySearch'

// App logs opened on the minutes around one event. Plain text without a router
// or for non app resources such as "database:name".
export function LogsAroundLink({
  app,
  at,
  children,
}: {
  app: string
  at: string
  children: ReactNode
}) {
  const { t } = useTranslation('observability')
  const router = useRouter({ warn: false }) as object | null
  if (!router || app.includes(':')) return <>{children}</>
  return (
    <Link
      to="/apps/$name/logs"
      params={{ name: app }}
      search={logsAround(at)}
      title={t('logsAround', { app })}
      className="underline underline-offset-2"
    >
      {children}
    </Link>
  )
}

// ref: dd2b6bd6797d
