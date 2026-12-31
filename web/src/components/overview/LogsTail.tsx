import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { buttonVariants } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { useLogStream } from '../../hooks/useLogStream'
import { levelOf } from './logLevels'
import { LogLevelTag } from '../LogLevelTag'
import { stripAnsiCodes } from '../../lib/ansi'
import { buildLiveLogStreamUrl } from '../../queries/liveLogs'

const TAIL_LINES = 6

export function LogsTail({ appName }: { appName: string }) {
  const { t } = useTranslation('appOverview')
  const { lines, connectionState } = useLogStream(
    buildLiveLogStreamUrl(appName),
    { pauseWhenHidden: true },
  )
  const tail = lines.slice(-TAIL_LINES)

  // Always open: a collapsible tail would shift the page when toggled.
  return (
    <Card size="sm" aria-label={t('liveLogsLabel')} role="region">
      <CardContent className="space-y-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <h2 className="text-sm font-semibold">{t('liveLogsLabel')}</h2>
          {tail.length === 0 ? (
            <p className="text-xs text-muted-foreground">
              {connectionState === 'error'
                ? t('logs.unavailable')
                : t('logs.empty')}
            </p>
          ) : null}
          <Link
            to="/apps/$name/logs"
            params={{ name: appName }}
            className={`${buttonVariants({ variant: 'ghost', size: 'xs' })} ml-auto`}
          >
            {t('logs.open')}
          </Link>
        </div>
        {tail.length > 0 ? (
          <ul className="space-y-0.5 font-mono text-xs">
            {tail.map((l) => (
              <li key={l.id} className="flex items-start gap-2">
                <LogLevelTag level={levelOf(l)} />
                <span className="min-w-0 break-words whitespace-pre-wrap">
                  {stripAnsiCodes(l.line)}
                </span>
              </li>
            ))}
          </ul>
        ) : null}
      </CardContent>
    </Card>
  )
}
