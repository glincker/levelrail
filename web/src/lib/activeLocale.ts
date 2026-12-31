// Dependency-free holder so shared code can read the UI language without importing i18next,
// which main.tsx deliberately loads dynamically to keep it out of the first-load bundle.
let current = 'en'

export function getActiveLocale(): string {
  return current
}

export function setActiveLocale(lang: string | undefined): void {
  if (lang) current = lang
}

type Values = Record<string, string | number>
type Translator = (key: string, defaultValue: string, values?: Values) => string
let translator: Translator | null = null

// The i18n module registers itself here so shared code can translate without importing it.
export function setTranslator(fn: Translator): void {
  translator = fn
}

export function translateShared(
  key: string,
  defaultValue: string,
  values?: Values,
): string {
  if (translator) return translator(key, defaultValue, values)
  if (!values) return defaultValue
  const one = values.count === 1 ? values.defaultValue_one : undefined
  return String(one ?? defaultValue).replace(
    /\{\{(\w+)\}\}/g,
    (match, name: string) => String(values[name] ?? match),
  )
}
