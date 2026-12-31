import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  DownloadGlassIcon,
  LockGlassIcon,
  MaximizeGlassIcon,
  MinimizeGlassIcon,
  PlugGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import {
  describeTerminalExit,
  parseTerminalEvent,
  terminalSocketUrl,
} from '@/lib/terminalSocket'
import { copyText } from '@/lib/clipboard'
import { logFileName } from '@/lib/logFilter'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'

const RecordingNotice = lazy(() =>
  import('@/components/apps/RecordingNotice').then((m) => ({
    default: m.RecordingNotice,
  })),
)

type TerminalState = 'idle' | 'connecting' | 'open' | 'closed'

// Two hand-picked palettes rather than reading CSS variables at runtime:
// xterm needs concrete hex colors for its 16 ANSI slots, which the
// design tokens do not define, and a terminal's colors are the program's
// output convention (red means error), not this dashboard's brand.
const DARK_THEME = {
  background: '#09090b',
  foreground: '#e4e4e7',
  cursor: '#e4e4e7',
  selectionBackground: '#3f3f46',
}

const LIGHT_THEME = {
  background: '#fafafa',
  foreground: '#18181b',
  cursor: '#18181b',
  selectionBackground: '#d4d4d8',
}

// Kept as a kind, not as text, so a language switch never restarts the session.
type Notice = { exit: string } | 'failed' | 'ended' | null

function prefersDarkTerminal(): boolean {
  return document.documentElement.classList.contains('dark')
}

// Draws with WebGL when it can. A missing chunk, no WebGL or a lost context
// leaves or restores xterm's DOM renderer.
async function loadWebglRenderer(term: Terminal, isDisposed: () => boolean) {
  try {
    const { WebglAddon } = await import('@xterm/addon-webgl')
    if (isDisposed()) return
    const webgl = new WebglAddon()
    webgl.onContextLoss(() => webgl.dispose())
    try {
      term.loadAddon(webgl)
    } catch {
      webgl.dispose()
    }
  } catch {
    // The DOM renderer is already drawing.
  }
}

// The whole scrollback as text, with soft-wrapped rows joined back into one line.
function sessionText(term: Terminal): string {
  const buffer = term.buffer.active
  let text = ''
  for (let i = 0; i < buffer.length; i += 1) {
    const line = buffer.getLine(i)
    if (!line) continue
    if (i > 0 && !line.isWrapped) text += '\n'
    text += line.translateToString(true)
  }
  return text.trimEnd()
}

/**
 * AppTerminal is a real interactive shell on the app's running
 * container: a PTY, keystroke-by-keystroke input, working arrow keys and
 * Ctrl-C, and a remote terminal that resizes with this one. It talks to
 * GET /api/v1/apps/{name}/terminal (internal/api/terminal.go) over a
 * WebSocket, which lib/terminalSocket.ts explains the choice of.
 *
 * A session opens on an explicit click, never on navigation: a shell can
 * read the plaintext secrets injected into the container, so opening one
 * should be something an operator did on purpose.
 *
 * execEnabled mirrors GET /api/v1/apps/{name}/exec-access
 * (queries/execAccess.ts, ExecAccessCard above this on the same route):
 * when false, this renders an explanatory disabled state instead of ever
 * opening the WebSocket, since the server would refuse the upgrade
 * anyway (internal/api/exec.go's requireExecAccess) and a failed
 * WebSocket handshake carries no readable body to explain why.
 */
export function AppTerminal({
  name,
  execEnabled = true,
  debugCopyId,
  description,
  replica,
}: {
  name: string
  /** Replica index to open the shell in, first replica when unset. */
  replica?: number
  execEnabled?: boolean
  /** Attach to this debug copy instead of the running app, and connect at once:
   *  starting the copy was already the operator's explicit click. */
  debugCopyId?: string
  /** Replaces the text that says the shell runs in the app's own container. */
  description?: string
}) {
  const containerRef = useRef<HTMLDivElement | null>(null)
  const terminalRef = useRef<Terminal | null>(null)
  const [sessionId, setSessionId] = useState(debugCopyId ? 1 : 0)
  const [state, setState] = useState<TerminalState>('idle')
  const [notice, setNotice] = useState<Notice>(null)
  const socketRef = useRef<WebSocket | null>(null)
  const { t } = useTranslation('uiShared')
  const [tall, setTall] = useState(false)
  const [copied, setCopied] = useState(false)
  const [recorded, setRecorded] = useState(false)

  const copyOutput = async () => {
    const term = terminalRef.current
    if (!term) return
    if ((await copyText(sessionText(term))) === false) return
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1500)
  }

  // Reconnecting or leaving the page drops the scrollback, so it can be saved.
  const downloadOutput = () => {
    const term = terminalRef.current
    if (!term) return
    const url = URL.createObjectURL(
      new Blob([sessionText(term)], { type: 'text/plain' }),
    )
    const a = document.createElement('a')
    a.href = url
    a.download = logFileName(new Date(), `${name}-terminal`)
    a.click()
    URL.revokeObjectURL(url)
  }

  const start = useCallback(() => {
    setNotice(null)
    setRecorded(false)
    setSessionId((current) => current + 1)
  }, [])

  const stop = useCallback(() => {
    socketRef.current?.close(1000, 'closed by the operator')
  }, [])

  useEffect(() => {
    const container = containerRef.current
    if (sessionId === 0 || !container) return

    const term = new Terminal({
      convertEol: false,
      cursorBlink: true,
      fontFamily:
        'ui-monospace, SFMono-Regular, "SF Mono", Menlo, Consolas, monospace',
      fontSize: 13,
      theme: prefersDarkTerminal() ? DARK_THEME : LIGHT_THEME,
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(container)
    fit.fit()
    terminalRef.current = term
    let disposed = false
    void loadWebglRenderer(term, () => disposed)

    setState('connecting')
    const socket = new WebSocket(
      terminalSocketUrl(
        name,
        { rows: term.rows, cols: term.cols },
        window.location,
        debugCopyId,
        replica,
      ),
    )
    socket.binaryType = 'arraybuffer'
    socketRef.current = socket

    const encoder = new TextEncoder()
    const sendInput = (data: string) => {
      if (socket.readyState === WebSocket.OPEN) {
        socket.send(encoder.encode(data))
      }
    }

    socket.onopen = () => {
      setState('open')
      // A fit while connecting was not sent, and the URL holds the older size.
      socket.send(
        JSON.stringify({ type: 'resize', rows: term.rows, cols: term.cols }),
      )
      term.focus()
    }
    socket.onmessage = (event: MessageEvent<ArrayBuffer | string>) => {
      if (typeof event.data === 'string') {
        const parsed = parseTerminalEvent(event.data)
        if (parsed?.type === 'recording') setRecorded(true)
        else if (parsed) setNotice({ exit: describeTerminalExit(parsed) })
        return
      }
      term.write(new Uint8Array(event.data))
    }
    socket.onerror = () => {
      setNotice((current) => current ?? 'failed')
    }
    socket.onclose = () => {
      setState('closed')
      setNotice((current) => current ?? 'ended')
    }

    const dataSub = term.onData(sendInput)
    // xterm emits onBinary for input it has already encoded as latin-1
    // (mouse reports, some paste paths), which must not be re-encoded.
    const binarySub = term.onBinary((data) => {
      if (socket.readyState !== WebSocket.OPEN) return
      const bytes = new Uint8Array(data.length)
      for (let i = 0; i < data.length; i += 1)
        bytes[i] = data.charCodeAt(i) & 0xff
      socket.send(bytes)
    })
    const resizeSub = term.onResize(({ rows, cols }) => {
      if (socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({ type: 'resize', rows, cols }))
      }
    })

    const observer = new ResizeObserver(() => {
      try {
        fit.fit()
      } catch {
        // fit throws while the container is detached or zero-sized
        // (a collapsed sidebar, a tab mid-transition); the next
        // observation re-fits once it has real dimensions again.
      }
    })
    observer.observe(container)

    return () => {
      disposed = true
      observer.disconnect()
      dataSub.dispose()
      binarySub.dispose()
      resizeSub.dispose()
      // A replaced socket still fires events, which would describe the wrong session.
      socket.onopen = null
      socket.onmessage = null
      socket.onerror = null
      socket.onclose = null
      socket.close(1000, 'terminal closed')
      socketRef.current = null
      term.dispose()
      terminalRef.current = null
    }
  }, [name, sessionId, debugCopyId, replica])

  // Theme changes retint the live terminal instead of restarting the
  // session, which would kill the operator's shell over a color change.
  useEffect(() => {
    const root = document.documentElement
    const apply = () => {
      const term = terminalRef.current
      if (term) {
        term.options.theme = prefersDarkTerminal() ? DARK_THEME : LIGHT_THEME
      }
    }
    const observer = new MutationObserver(apply)
    observer.observe(root, { attributes: true, attributeFilter: ['class'] })
    return () => observer.disconnect()
  }, [])

  const connected = state === 'open'

  if (!execEnabled) {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <TerminalGlassIcon className="size-5" />
            {t('appTerminal.title')}
          </CardTitle>
          <CardDescription>{t('appTerminal.description')}</CardDescription>
        </CardHeader>
        <CardContent>
          <div className="flex items-center gap-3 rounded-md border border-dashed p-4 text-sm text-muted-foreground">
            <LockGlassIcon className="size-6 shrink-0" />
            <p>{t('appTerminal.disabled')}</p>
          </div>
        </CardContent>
      </Card>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <TerminalGlassIcon className="size-5" />
          {t('appTerminal.title')}
        </CardTitle>
        <CardDescription>
          {description ?? t('appTerminal.description')}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant={connected ? 'success' : 'muted'}>
            {t(`appTerminal.${state}`)}
          </Badge>
          {connected ? (
            <Button type="button" variant="outline" size="sm" onClick={stop}>
              <PlugGlassIcon className="size-5" data-icon="inline-start" />
              {t('appTerminal.disconnect')}
            </Button>
          ) : (
            <Button type="button" size="sm" onClick={start}>
              <PlugGlassIcon className="size-5" data-icon="inline-start" />
              {sessionId === 0
                ? t('appTerminal.start')
                : t('appTerminal.reconnect')}
            </Button>
          )}
          {sessionId > 0 ? (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => void copyOutput()}
              >
                {copied ? (
                  <CheckGlassIcon className="size-5" data-icon="inline-start" />
                ) : (
                  <CopyGlassIcon className="size-5" data-icon="inline-start" />
                )}
                {copied ? t('appTerminal.copied') : t('appTerminal.copyOutput')}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={downloadOutput}
              >
                <DownloadGlassIcon
                  className="size-5"
                  data-icon="inline-start"
                />
                {t('appTerminal.download')}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                aria-pressed={tall}
                onClick={() => setTall((v) => !v)}
              >
                {tall ? (
                  <MinimizeGlassIcon
                    className="size-5"
                    data-icon="inline-start"
                  />
                ) : (
                  <MaximizeGlassIcon
                    className="size-5"
                    data-icon="inline-start"
                  />
                )}
                {tall ? t('appTerminal.shrink') : t('appTerminal.expand')}
              </Button>
            </>
          ) : null}
          {notice ? (
            <span className="text-xs text-muted-foreground">
              {typeof notice === 'string'
                ? t(`appTerminal.${notice}`)
                : notice.exit}
            </span>
          ) : null}
        </div>

        {recorded ? (
          <Suspense fallback={null}>
            <RecordingNotice />
          </Suspense>
        ) : null}

        <div
          aria-label={t('appTerminal.region', { name })}
          className={`w-full overflow-hidden rounded-md border bg-zinc-50 p-2 dark:bg-zinc-950 ${sessionId === 0 ? 'min-h-40' : tall ? 'h-[75vh]' : 'h-96'}`}
        >
          {/* Never given React children: xterm owns this subtree once a
              session starts, and the two must not both manage it. */}
          <div
            ref={containerRef}
            className={sessionId === 0 ? 'hidden' : 'h-full w-full'}
          />
          {sessionId === 0 ? (
            <p className="p-4 text-sm text-muted-foreground">
              {t('appTerminal.idleHint')}
            </p>
          ) : null}
        </div>
      </CardContent>
    </Card>
  )
}
