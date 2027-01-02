import type { BackendModule, ReadCallback } from 'i18next'
import { fetchAddonNamespace } from './addons'
import { PSEUDO_LOCALE, pseudoResource } from './pseudo'
import { SUPPORTED_LANGUAGES } from './supported'

type Loader = () => Promise<{
  load: (namespace: string) => Promise<{ default: object }>
}>

// A new language adds one module in ./loaders and one line here (a test fails if either is missing).
const loaders: Record<string, Loader> = {
  en: () => import('./loaders/en'),
  'en-GB': () => import('./loaders/en-GB'),
  es: () => import('./loaders/es'),
  de: () => import('./loaders/de'),
  fr: () => import('./loaders/fr'),
  'pt-BR': () => import('./loaders/pt-BR'),
  ja: () => import('./loaders/ja'),
  'zh-CN': () => import('./loaders/zh-CN'),
  ru: () => import('./loaders/ru'),
  af: () => import('./loaders/af'),
  ar: () => import('./loaders/ar'),
  ca: () => import('./loaders/ca'),
  cs: () => import('./loaders/cs'),
  da: () => import('./loaders/da'),
  el: () => import('./loaders/el'),
  fi: () => import('./loaders/fi'),
  he: () => import('./loaders/he'),
  hu: () => import('./loaders/hu'),
  it: () => import('./loaders/it'),
  ko: () => import('./loaders/ko'),
  nl: () => import('./loaders/nl'),
  no: () => import('./loaders/no'),
  pl: () => import('./loaders/pl'),
  'pt-PT': () => import('./loaders/pt-PT'),
  ro: () => import('./loaders/ro'),
  sr: () => import('./loaders/sr'),
  sv: () => import('./loaders/sv'),
  tr: () => import('./loaders/tr'),
  uk: () => import('./loaders/uk'),
  vi: () => import('./loaders/vi'),
  'zh-TW': () => import('./loaders/zh-TW'),
}

export const LOADER_LANGUAGES = Object.keys(loaders)

function importNamespace(language: string, namespace: string) {
  // Generated from en at runtime, dev builds only.
  if (import.meta.env.DEV && language === PSEUDO_LOCALE) {
    return loaders.en!()
      .then((m) => m.load(namespace))
      .then((mod) => ({ default: pseudoResource(mod.default) as object }))
  }
  // A registered language with nothing delivered yet stays open to add-on packs.
  const loader = SUPPORTED_LANGUAGES.includes(language)
    ? loaders[language]
    : undefined
  // No bundled loader: try an installed add-on pack (never for en, so first paint is unaffected).
  if (!loader) return fetchAddonNamespace(language, namespace)
  return loader().then((m) => m.load(namespace))
}

export const lazyBackend: BackendModule = {
  type: 'backend',
  init: () => {},
  read: (language: string, namespace: string, callback: ReadCallback) => {
    importNamespace(language, namespace)
      .then((mod: { default: object }) => {
        callback(null, mod.default)
      })
      .catch((err: unknown) => {
        // A locale may ship only some namespaces: missing keys fall back to English.
        if (language !== 'en') {
          callback(null, {})
          return
        }
        callback(err instanceof Error ? err : String(err), null)
      })
  },
}
