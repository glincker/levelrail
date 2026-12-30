import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NO_AUTOFILL } from '@/lib/noAutofill'
import { usePasteT } from './usePasteT'

export interface PasteFilled {
  what: string
  /** Translated field labels. Never values: a pasted value may be a secret. */
  fields: string[]
  note?: string
  undo: () => void
}

type Status =
  | { state: 'idle' }
  | { state: 'filled'; filled: PasteFilled }
  | { state: 'undone' }
  | { state: 'failed'; reason: string | null }

interface Props<T> {
  label: string
  /** What the row takes, named in the line shown when nothing matched. */
  accepts: string
  placeholder?: string
  /** Mask the input, for text that can carry a credential. */
  secret?: boolean
  parse: (text: string) => T | null
  explain?: (text: string) => string | null
  fill: (result: T) => PasteFilled
}

/** PasteToFill is one row above a create form: paste or press Enter to fill it, with Undo. */
export function PasteToFill<T>({
  label,
  accepts,
  placeholder,
  secret = false,
  parse,
  explain,
  fill,
}: Readonly<Props<T>>) {
  const id = useId()
  const tp = usePasteT()
  const { i18n } = useTranslation('formChecks', { useSuspense: false })
  const [text, setText] = useState('')
  const [status, setStatus] = useState<Status>({ state: 'idle' })

  function run(raw: string) {
    const value = raw.trim()
    if (value === '') return
    const result = parse(value)
    if (result === null) {
      setText(raw)
      setStatus({ state: 'failed', reason: explain?.(value) ?? null })
      return
    }
    setText('')
    setStatus({ state: 'filled', filled: fill(result) })
  }

  let message = ''
  if (status.state === 'filled') {
    const fields = new Intl.ListFormat(i18n.language).format(
      status.filled.fields,
    )
    message = [
      tp('status', { what: status.filled.what, fields }),
      status.filled.note,
    ]
      .filter(Boolean)
      .join(' ')
  } else if (status.state === 'failed') {
    message = [status.reason, tp('failed', { accepts })]
      .filter(Boolean)
      .join(' ')
  } else if (status.state === 'undone') {
    message = tp('undone')
  }

  return (
    <div className="min-w-0 space-y-1">
      <Label htmlFor={id}>{label}</Label>
      <div className="flex items-center gap-2">
        <Input
          id={id}
          {...NO_AUTOFILL}
          type={secret ? 'password' : 'text'}
          spellCheck={false}
          className="min-w-0 flex-1 font-mono"
          placeholder={placeholder}
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setStatus({ state: 'idle' })
          }}
          onPaste={(e) => {
            const pasted = e.clipboardData.getData('text')
            if (pasted.trim() === '') return
            e.preventDefault()
            run(pasted)
          }}
          onKeyDown={(e) => {
            if (e.key !== 'Enter') return
            // Enter here must not submit the form around the row.
            e.preventDefault()
            run(text)
          }}
        />
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={text.trim() === ''}
          onClick={() => {
            run(text)
          }}
        >
          {tp('fill')}
        </Button>
      </div>
      <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
        <p role="status" aria-live="polite" className="min-w-0 break-words">
          {message}
        </p>
        {status.state === 'filled' ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              status.filled.undo()
              setStatus({ state: 'undone' })
            }}
          >
            {tp('undo')}
          </Button>
        ) : null}
      </div>
    </div>
  )
}

// ref: a84044e20a9f
