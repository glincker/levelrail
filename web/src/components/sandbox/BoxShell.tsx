import '@xterm/xterm/css/xterm.css'
import { useEffect, useLayoutEffect, useRef } from 'react'
import type { Terminal } from '@xterm/xterm'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  backspace,
  deleteForward,
  EMPTY_LINE,
  insertText,
  moveCursor,
  pushHistory,
  type LineState,
} from '@/lib/cliConsoleLine'
import { mountConsoleTerminal } from '@/lib/cliConsoleTerminal'
import { GREEN, RESET } from '@/lib/cliConsoleTheme'
import { formatOutcome, toLine, type ShellEntry } from './shellText'

const isPending = (entry: ShellEntry | undefined) =>
  entry !== undefined && entry.result === undefined && entry.error === undefined

/**
 * A line-mode shell: it edits one command and prints finished results. The
 * host owns the draft, so its Run button and examples act on the same line.
 */
export default function BoxShell({
  label,
  prompt,
  value,
  entries,
  locked,
  onChange,
  onSubmit,
}: {
  label: string
  prompt: string
  value: string
  entries: ShellEntry[]
  /** Keeps the draft visible but fixed, for example while a box starts. */
  locked: boolean
  onChange: (value: string) => void
  onSubmit: (value: string) => void
}) {
  const t = useUntypedNamespaceT('instabox')
  const container = useRef<HTMLDivElement>(null)
  const term = useRef<Terminal | null>(null)
  const line = useRef<LineState>(EMPTY_LINE)
  const cursorRow = useRef(0)
  const promptShown = useRef(false)
  const echoed = useRef(new Set<number>())
  const printed = useRef(new Set<number>())
  const history = useRef<string[]>([])
  const historyIndex = useRef(-1)
  const beforeHistory = useRef('')
  const props = useRef({ prompt, locked, onChange, onSubmit })

  const erase = () => {
    const up = cursorRow.current
    cursorRow.current = 0
    if (!promptShown.current) return
    promptShown.current = false
    term.current?.write(`${up > 0 ? `\x1b[${String(up)}A` : ''}\r\x1b[J`)
  }

  const draw = () => {
    const xterm = term.current
    if (!xterm) return
    erase()
    const { buffer, cursor } = line.current
    const head = `${props.current.prompt} $ `
    const cols = Math.max(1, xterm.cols)
    const end = head.length + buffer.length
    const at = head.length + cursor
    const wrapFix = end % cols === 0 ? ' \r' : ''
    const rowsBack = Math.max(0, Math.floor(end / cols) - Math.floor(at / cols))
    const col = at % cols
    xterm.write(
      `${GREEN}${head}${RESET}${buffer}${wrapFix}` +
        `${rowsBack > 0 ? `\x1b[${String(rowsBack)}A` : ''}\r` +
        (col > 0 ? `\x1b[${String(col)}C` : ''),
    )
    cursorRow.current = Math.floor(at / cols)
    promptShown.current = true
  }

  const edit = (next: LineState) => {
    const changed = next.buffer !== line.current.buffer
    line.current = next
    draw()
    if (changed) props.current.onChange(next.buffer)
  }

  const browse = (step: -1 | 1) => {
    const all = history.current
    if (all.length === 0) return
    const from = historyIndex.current
    if (from === -1) {
      if (step === 1) return
      beforeHistory.current = line.current.buffer
    }
    const to = from === -1 ? all.length - 1 : from + step
    if (to < 0) return
    historyIndex.current = to >= all.length ? -1 : to
    const buffer = all[to] ?? beforeHistory.current
    edit({ buffer, cursor: buffer.length })
  }

  const onData = (data: string) => {
    const now = line.current
    if (data === '\x0c') {
      term.current?.write('\x1b[2J\x1b[3J\x1b[H')
      cursorRow.current = 0
      if (promptShown.current) draw()
      return
    }
    // Nothing typed while a command runs can reach it, so drop it.
    if (!promptShown.current || props.current.locked) return
    switch (data) {
      case '\r':
        props.current.onSubmit(now.buffer)
        return
      case '\x7f':
      case '\b':
        edit(backspace(now))
        return
      case '\x1b[3~':
        edit(deleteForward(now))
        return
      case '\x1b[D':
      case '\x02':
        edit(moveCursor(now, now.cursor - 1))
        return
      case '\x1b[C':
      case '\x06':
        edit(moveCursor(now, now.cursor + 1))
        return
      case '\x1b[H':
      case '\x1bOH':
      case '\x01':
        edit(moveCursor(now, 0))
        return
      case '\x1b[F':
      case '\x1bOF':
      case '\x05':
        edit(moveCursor(now, now.buffer.length))
        return
      case '\x1b[A':
        browse(-1)
        return
      case '\x1b[B':
        browse(1)
        return
      case '\x03':
      case '\x15':
        historyIndex.current = -1
        edit(EMPTY_LINE)
        return
    }
    if (data.startsWith('\x1b')) return
    // A pasted line break becomes a space: pasting never runs anything.
    const text = toLine(data)
    if (text) edit(insertText(now, text))
  }
  const onDataRef = useRef(onData)

  useLayoutEffect(() => {
    props.current = { prompt, locked, onChange, onSubmit }
    onDataRef.current = onData
  })

  useLayoutEffect(() => {
    const host = container.current
    if (!host) return
    const mounted = mountConsoleTerminal(host, {
      onData: (data) => {
        onDataRef.current(data)
      },
      appNames: () => [],
      onSelectApp: () => undefined,
    })
    term.current = mounted.term
    mounted.term.options.screenReaderMode = true
    // Tab leaves the terminal, so keyboard users are never trapped in it.
    mounted.term.attachCustomKeyEventHandler((event) => event.key !== 'Tab')
    echoed.current.clear()
    printed.current.clear()
    promptShown.current = false
    cursorRow.current = 0
    return () => {
      term.current = null
      mounted.dispose()
    }
  }, [])

  useEffect(() => {
    term.current?.textarea?.setAttribute('aria-label', label)
  }, [label])

  // Layout effects, so a key typed after the commit cannot be overwritten.
  useLayoutEffect(() => {
    if (value === line.current.buffer) return
    line.current = { buffer: value, cursor: value.length }
    if (promptShown.current) draw()
  })

  useLayoutEffect(() => {
    history.current = entries.reduce<string[]>(
      (all, entry) => pushHistory(all, entry.command),
      [],
    )
    historyIndex.current = -1
    for (const entry of entries) {
      if (!echoed.current.has(entry.id)) {
        erase()
        echoed.current.add(entry.id)
        term.current?.write(
          `${GREEN}${prompt} $ ${RESET}${toLine(entry.command)}\r\n`,
        )
      }
      if (!isPending(entry) && !printed.current.has(entry.id)) {
        printed.current.add(entry.id)
        term.current?.write(formatOutcome(entry, t))
      }
    }
    if (!isPending(entries.at(-1)) && !promptShown.current) draw()
  })

  return <div ref={container} className="size-full" />
}

// ref: 877ec14eb3bb
