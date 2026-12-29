import { getActiveLocale } from './activeLocale'

let preferredTimeZone: string | undefined

/** setPreferredTimeZone applies the signed-in user's timezone preference to every absolute date shown. */
export function setPreferredTimeZone(tz: string | undefined): void {
  preferredTimeZone = tz && tz !== '' ? tz : undefined
}

/** formatDay renders only the date, in the preferred timezone. */
export function formatDay(at: string): string {
  const date = new Date(at)
  if (Number.isNaN(date.getTime())) return ''
  return new Intl.DateTimeFormat(getActiveLocale(), {
    dateStyle: 'medium',
    timeZone: preferredTimeZone,
  }).format(date)
}

/** formatAbsolute renders an instant in the preferred timezone, falling back to the browser's. */
export function formatAbsolute(at: string | Date): string {
  const date = at instanceof Date ? at : new Date(at)
  if (Number.isNaN(date.getTime())) return ''
  const style: Intl.DateTimeFormatOptions = {
    dateStyle: 'medium',
    timeStyle: 'short',
  }
  try {
    return new Intl.DateTimeFormat(getActiveLocale(), {
      ...style,
      timeZone: preferredTimeZone,
    }).format(date)
  } catch {
    return new Intl.DateTimeFormat(undefined, style).format(date)
  }
}
