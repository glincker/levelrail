import type { BackendModule, ReadCallback } from 'i18next'
import { fetchAddonNamespace } from './addons'
import { PSEUDO_LOCALE, pseudoResource } from './pseudo'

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
}

export const LOADER_LANGUAGES = Object.keys(loaders)

function importNamespace(language: string, namespace: string) {
  // Generated from en at runtime, dev builds only.
  if (import.meta.env.DEV && language === PSEUDO_LOCALE) {
    return loaders.en!()
      .then((m) => m.load(namespace))
      .then((mod) => ({ default: pseudoResource(mod.default) as object }))
  }
  const loader = loaders[language]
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
