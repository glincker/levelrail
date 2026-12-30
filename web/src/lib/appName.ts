import i18n from 'i18next'

// Mirrors spec.ValidateNewAppName for early feedback; the server stays the authority
// (it also refuses reserved platform names).
export const APP_NAME_MAX = 63
const NAME_PATTERN = /^[a-z][a-z0-9-]*$/
const PREVIEW_SUFFIX = /(-pr-[0-9]+)+$/
const CANARY_SUFFIX = '--canary'

export type AppNameProblem =
  'format' | 'tooLong' | 'previewSuffix' | 'canarySuffix'

export function appNameProblem(value: string): AppNameProblem | null {
  const name = value.trim()
  if (name === '') return null
  if (!NAME_PATTERN.test(name)) return 'format'
  if (name.length > APP_NAME_MAX) return 'tooLong'
  if (PREVIEW_SUFFIX.test(name)) return 'previewSuffix'
  if (name.endsWith(CANARY_SUFFIX)) return 'canarySuffix'
  return null
}

// Ready to send as is: empty and padded names are not.
export function isAppName(name: string): boolean {
  return name !== '' && name === name.trim() && appNameProblem(name) === null
}

// Returns a valid name close to the typed one, or undefined when nothing is left.
export function suggestAppName(value: string): string | undefined {
  const name = value
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^[^a-z]+/, '')
    .slice(0, APP_NAME_MAX)
    .replace(/-+$/, '')
    .replace(PREVIEW_SUFFIX, '')
  return name === '' ? undefined : name
}

export const APP_NAME_MESSAGE_KEYS = {
  format: 'fields.nameFormat',
  tooLong: 'fields.nameTooLong',
  previewSuffix: 'fields.namePreviewSuffix',
  canarySuffix: 'fields.nameCanarySuffix',
} as const satisfies Record<AppNameProblem, string>

// For validators outside React; components translate the key with their own t.
export function appNameMessage(problem: AppNameProblem): string {
  return i18n.t(`newApp:${APP_NAME_MESSAGE_KEYS[problem]}`)
}
