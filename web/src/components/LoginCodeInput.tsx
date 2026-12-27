import { Fragment, useLayoutEffect, useRef, useState } from 'react'
import { LOGIN_CODE_LENGTH, normaliseLoginCode } from '../lib/loginCode'
import { cn } from '../lib/utils'
import { Input } from './ui/input'

const split = LOGIN_CODE_LENGTH / 2
const cells = Array.from({ length: LOGIN_CODE_LENGTH }, (_, i) => i)
const indexOfCell = (i: number) => (i < split ? i : i + 1)

/** One native control keeps autofill, selection and screen reader navigation intact. */
export function LoginCodeInput({
  value,
  onChange,
  invalid,
  pending,
}: {
  value: string
  onChange: (code: string) => void
  invalid: boolean
  pending: boolean
}) {
  const ref = useRef<HTMLInputElement>(null)
  const [range, setRange] = useState<[number, number]>([0, 0])
  const caret = useRef<number | null>(null)
  function syncSelection() {
    const el = ref.current
    if (el) setRange([el.selectionStart ?? 0, el.selectionEnd ?? 0])
  }
  useLayoutEffect(() => {
    const pos = caret.current
    if (pos === null) return
    caret.current = null
    ref.current?.setSelectionRange(pos, pos)
    syncSelection()
  }, [value])

  function update(raw: string, position: number) {
    const next = normaliseLoginCode(raw)
    const pos = normaliseLoginCode(raw.slice(0, position)).length
    if (next === value) {
      ref.current?.setSelectionRange(pos, pos)
      syncSelection()
      return
    }
    caret.current = pos
    onChange(next)
  }

  return (
    <div
      dir="ltr"
      className="group/code relative flex items-center gap-1 sm:gap-2"
    >
      <Input
        ref={ref}
        id="code-login-code"
        name="code"
        autoFocus
        autoComplete="one-time-code"
        inputMode="text"
        autoCapitalize="characters"
        autoCorrect="off"
        spellCheck={false}
        aria-describedby="code-login-status"
        aria-invalid={invalid}
        readOnly={pending}
        value={value}
        className="absolute inset-0 z-10 h-full! cursor-text opacity-0"
        onSelect={syncSelection}
        onFocus={syncSelection}
        onClick={(event) => {
          if (!event.detail || event.detail > 1) return
          const el = event.currentTarget
          const boxes = el.parentElement?.querySelectorAll('[data-code-cell]')
          boxes?.forEach((box, i) => {
            const { left, right } = box.getBoundingClientRect()
            if (event.clientX < left || event.clientX > right) return
            const pos = Math.min(indexOfCell(i), value.length)
            el.setSelectionRange(pos, Math.min(pos + 1, value.length))
            syncSelection()
          })
        }}
        onKeyDown={(event) => {
          const el = event.currentTarget
          if (el.selectionStart !== el.selectionEnd || !value.includes('-'))
            return
          if (event.key === 'Backspace' && el.selectionStart === split + 1)
            el.setSelectionRange(split - 1, split + 1)
          if (event.key === 'Delete' && el.selectionStart === split)
            el.setSelectionRange(split, split + 2)
        }}
        onPaste={(event) => {
          const text = event.clipboardData.getData('text').trim()
          const compact = text.replace(/[\s-]/g, '')
          if (
            /^[a-z0-9\s-]+$/i.test(text) &&
            compact.length < LOGIN_CODE_LENGTH
          )
            return
          event.preventDefault()
          const matches = text.match(/\b[a-z0-9]{4}-[a-z0-9]{4}\b/gi)
          // Two ordinary words can look like a space-separated code.
          const standalone =
            /^[a-z0-9]{8}$/i.test(compact) &&
            (!/\s/.test(text) || /[0-9-]/.test(text))
          const code = standalone
            ? compact
            : matches?.length === 1
              ? matches[0]
              : null
          if (code) update(code, code.length)
        }}
        onChange={(event) => {
          const el = event.currentTarget
          update(el.value, el.selectionStart ?? el.value.length)
        }}
      />
      {cells.map((i) => {
        const pos = indexOfCell(i)
        const selected =
          range[0] === range[1]
            ? i ===
              Math.min(
                range[0] > split ? range[0] - 1 : range[0],
                LOGIN_CODE_LENGTH - 1,
              )
            : pos >= range[0] && pos < range[1]
        return (
          <Fragment key={i}>
            {i === split && (
              <span aria-hidden="true" className="text-muted-foreground">
                -
              </span>
            )}
            <span
              data-code-cell=""
              aria-hidden="true"
              className={cn(
                'grid h-12 min-w-0 flex-1 place-items-center rounded-lg border border-input bg-card shadow-(--glinr-elev-1) font-mono text-xl font-medium motion-safe:transition-colors',
                invalid && 'border-destructive',
                selected &&
                  'group-focus-within/code:bg-(--glinr-accent-soft) group-focus-within/code:ring-2 group-focus-within/code:ring-(--glinr-accent-ring)',
              )}
            >
              {value[pos]}
            </span>
          </Fragment>
        )
      })}
    </div>
  )
}

// ref: 0531e0e37f7b
