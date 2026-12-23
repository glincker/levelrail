import { useEffect, useId, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { ClipReveal } from '@/components/ui/ClipReveal'

type InlineEditProps = {
  value: string
  /** Resolves when saved; a rejection shows its message inline. */
  onSave: (next: string) => Promise<void> | void
  /** Returns an error message, or null when valid. */
  validate?: (next: string) => string | null
  /** Accessible name for the edit button and input, from t(). */
  label: string
  className?: string
}

// A text button that turns into an input: Enter saves, Escape cancels, blur
// saves only when the value changed and is valid, otherwise cancels.
export function InlineEdit({
  value,
  onSave,
  validate,
  label,
  className,
}: InlineEditProps) {
  const { t } = useTranslation('common')
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState(value)
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const errorId = useId()

  useEffect(() => {
    if (!editing) return
    inputRef.current?.focus()
    inputRef.current?.select()
  }, [editing])

  function cancel() {
    setEditing(false)
    setError(null)
    setDraft(value)
  }

  async function commit() {
    const next = draft.trim()
    if (next === value) return cancel()
    const problem = validate?.(next) ?? null
    if (problem) {
      setError(problem)
      return
    }
    setPending(true)
    try {
      await onSave(next)
      setEditing(false)
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : t('inlineEdit.failed'))
    } finally {
      setPending(false)
    }
  }

  function onKeyDown(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === 'Enter') {
      e.preventDefault()
      void commit()
    } else if (e.key === 'Escape') {
      e.preventDefault()
      cancel()
    }
  }

  if (!editing) {
    return (
      <button
        type="button"
        aria-label={label}
        onClick={() => {
          setDraft(value)
          setEditing(true)
        }}
        className={cn(
          'min-w-0 truncate rounded-sm text-left hover:underline hover:decoration-dotted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
          className,
        )}
      >
        <ClipReveal text={label} />
        {value}
      </button>
    )
  }

  return (
    <span className="flex min-w-0 flex-col gap-1">
      <Input
        ref={inputRef}
        value={draft}
        aria-label={label}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? errorId : undefined}
        aria-busy={pending}
        disabled={pending}
        onChange={(e) => {
          setDraft(e.target.value)
          setError(null)
        }}
        onKeyDown={onKeyDown}
        onBlur={() => {
          if (!pending) void commit()
        }}
        className={cn('h-8 max-w-sm', className)}
      />
      {error && (
        <span id={errorId} role="alert" className="text-xs text-destructive">
          {error}
        </span>
      )}
    </span>
  )
}

// ref: a354f9239e88
