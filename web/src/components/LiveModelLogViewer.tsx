import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { formatNumber } from '@/lib/formatDate'
import { useLogStream } from '../hooks/useLogStream'
import { buildLiveModelLogStreamUrl } from '../queries/liveModelLogs'
import { LogConnectionBadge } from './LogConnectionBadge'
import { LogTerminal } from './LogTerminal'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

export function LiveModelLogViewer({ modelName }: { modelName: string }) {
  const t = useUntypedNamespaceT('models')
  const { t: tLogs } = useTranslation('observability')
  const { lines, connectionState, isPaused, pause, resume, retry } =
    useLogStream(buildLiveModelLogStreamUrl(modelName), {
      pauseWhenHidden: true,
    })
  return (
    <div className="flex h-full flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-muted-foreground">
          {lines.length > 0
            ? t('liveLog.lines', { lines: formatNumber(lines.length) })
            : t('liveLog.waiting')}
        </p>
        <div className="flex items-center gap-2">
          {connectionState === 'error' ? (
            <Button type="button" size="xs" variant="outline" onClick={retry}>
              {tLogs('liveLogs.reconnect')}
            </Button>
          ) : null}
          <LogConnectionBadge state={connectionState} />
        </div>
      </div>
      <LogTerminal
        resourceName={modelName}
        lines={lines}
        isPaused={isPaused}
        pause={pause}
        resume={resume}
        heightClassName="h-[60vh]"
      />
    </div>
  )
}
