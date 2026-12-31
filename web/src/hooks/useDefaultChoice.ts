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

// Fills a required select that is still empty: the only option, else the last
// one used on this form. Not for destructive dialogs.
export function useDefaultChoice(
  form: string,
  options: readonly { id: string }[],
  value: string,
  onChoose: (id: string) => void,
  active = true,
): void {
  const only = options.length === 1 ? options[0]?.id : undefined
  const last = lastChoice(form)
  const pick = only ?? (options.some((o) => o.id === last) ? last : undefined)
  useEffect(() => {
    if (active && value === '' && pick) onChoose(pick)
  }, [active, value, pick, onChoose])
}

// ref: 2f38a4e4ecae
