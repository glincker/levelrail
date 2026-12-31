import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { Terminal } from '@xterm/xterm'
import '@xterm/xterm/css/xterm.css'
import { sanitizeTerminalText } from '@/lib/terminalSanitize'
import { useTerminalReplay } from '../../queries/terminalRecordings'
import { LoadError } from '../LoadError'

/** Read-only replay of one recording. The text is filtered before xterm sees it. */
export function TerminalReplay({ name, id }: { name: string; id: string }) {
  const { t } = useTranslation('terminalRecording')
  const replay = useTerminalReplay(name, id)
  const containerRef = useRef<HTMLDivElement | null>(null)
  const text = replay.data?.text

  useEffect(() => {
    const container = containerRef.current
    if (text === undefined || !container) return
    const term = new Terminal({
      convertEol: true,
      disableStdin: true,
      fontSize: 13,
      rows: 20,
      cols: 100,
      scrollback: 100000,
    })
    term.open(container)
    term.write(sanitizeTerminalText(text))
    return () => term.dispose()
  }, [text])

  if (replay.isError) {
    return (
      <LoadError
        title={t('loadFailed')}
        error={replay.error}
        onRetry={() => void replay.refetch()}
      />
    )
  }
  return (
    <div className="space-y-2">
      {replay.data?.damaged ? (
        <p role="alert" className="text-sm text-destructive">
          {t('damaged')}
        </p>
      ) : null}
      {replay.isPending ? (
        <p className="text-sm text-muted-foreground">{t('loading')}</p>
      ) : null}
      <div
        ref={containerRef}
        aria-label={t('region')}
        className="overflow-auto rounded-md border bg-zinc-950 p-2"
      />
    </div>
  )
}
