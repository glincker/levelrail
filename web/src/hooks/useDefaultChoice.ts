import { useEffect } from 'react'

const PREFIX = 'levelrail.lastChoice.'

function lastChoice(form: string): string {
  try {
    return window.localStorage.getItem(PREFIX + form) ?? ''
  } catch {
    return ''
  }
}

export function rememberChoice(form: string, id: string): void {
  try {
    if (id) window.localStorage.setItem(PREFIX + form, id)
  } catch {
    // Storage can be unavailable; the form just asks again next time.
  }
}

/** The only option, else the last one used on this form. */
export function defaultChoiceOf(
  form: string,
  options: readonly { id: string }[],
): string | undefined {
  if (options.length === 1) return options[0]?.id
  const last = lastChoice(form)
  return options.some((o) => o.id === last) ? last : undefined
}

// Fills a required select that is still empty: the only option, else the last
// one used on this form. Not for destructive dialogs.
export function useDefaultChoice(
  form: string,
  options: readonly { id: string }[],
  value: string,
  onChoose: (id: string) => void,
  active = true,
): void {
  const pick = defaultChoiceOf(form, options)
  useEffect(() => {
    if (active && value === '' && pick) onChoose(pick)
  }, [active, value, pick, onChoose])
}

// ref: 2f38a4e4ecae
