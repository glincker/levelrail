import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { useLogStream } from '../../hooks/useLogStream'
import { levelOf } from './logLevels'
import { LogLevelTag } from '../LogLevelTag'
import { stripAnsiCodes } from '../../lib/ansi'
import { buildLiveLogStreamUrl } from '../../queries/liveLogs'
import { LOG_EMPTY_MESSAGE } from '../../lib/logMessages'

const TAIL_LINES = 6

function TailBody({ appName }: { appName: string }) {
  const { lines, connectionState } = useLogStream(
    buildLiveLogStreamUrl(appName),
  )
  const tail = lines.slice(-TAIL_LINES)
  if (tail.length === 0) {
    return (
      <p className="px-3 py-2 text-xs text-muted-foreground">
        {connectionState === 'error'
          ? 'Log stream unavailable.'
          : LOG_EMPTY_MESSAGE}
      </p>
    )
  }
  return (
    <ul className="space-y-0.5 px-3 py-2 font-mono text-xs">
      {tail.map((l) => (
        <li key={l.id} className="flex items-start gap-2">
          <LogLevelTag level={levelOf(l)} />
          <span className="min-w-0 break-words whitespace-pre-wrap">
            {stripAnsiCodes(l.line)}
          </span>
        </li>
      ))}
    </ul>
  )
}

export function LogsTail({ appName }: { appName: string }) {
  const { t } = useTranslation('appOverview')

  // Always open: a collapsible tail would shift the page when toggled.
  return (
    <section
      aria-label={t('liveLogsLabel')}
      className="rounded-xl border border-border bg-card"
    >
      <div className="flex items-center justify-between px-3 py-2">
        <h2 className="text-sm font-medium">Live logs</h2>
        <Link
          to="/apps/$name/logs"
          params={{ name: appName }}
          className="text-xs text-primary underline-offset-2 hover:underline"
        >
          Open logs
        </Link>
      </div>
      <TailBody appName={appName} />
    </section>
  )
}
