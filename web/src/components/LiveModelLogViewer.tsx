import { useLogStream } from '../hooks/useLogStream'
import { buildLiveModelLogStreamUrl } from '../queries/liveModelLogs'
import { LogConnectionBadge } from './LogConnectionBadge'
import { LogTerminal } from './LogTerminal'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

export function LiveModelLogViewer({ modelName }: { modelName: string }) {
  const t = useUntypedNamespaceT('models')
  const { lines, connectionState, isPaused, pause, resume } = useLogStream(
    buildLiveModelLogStreamUrl(modelName),
  )
  return (
    <div className="flex h-full flex-col gap-2">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-muted-foreground">
          {lines.length > 0
            ? t('liveLog.lines', { lines: lines.length.toLocaleString() })
            : t('liveLog.waiting')}
        </p>
        <LogConnectionBadge state={connectionState} />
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
