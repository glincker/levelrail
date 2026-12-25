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

export function appNameMessage(problem: AppNameProblem): string {
  switch (problem) {
    case 'format':
      return i18n.t('newApp:fields.nameFormat')
    case 'tooLong':
      return i18n.t('newApp:fields.nameTooLong')
    case 'previewSuffix':
      return i18n.t('newApp:fields.namePreviewSuffix')
    case 'canarySuffix':
      return i18n.t('newApp:fields.nameCanarySuffix')
  }
}
