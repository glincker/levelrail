// `en` is US English (stored preferences and the API keep using it); `en-GB` is an overlay that falls back to it.
// New language: add its code here and a locales/<code>/ folder; untranslated namespaces and keys fall back to en.
const BUILT_IN_LANGUAGES = [
  'en',
  'en-GB',
  'es',
  'de',
  'fr',
  'pt-BR',
  'ja',
  'zh-CN',
  'ru',
]

// Translated on Crowdin. Each one turns on by itself once its common.json lands.
const CROWDIN_LANGUAGES = [
  'af',
  'ar',
  'ca',
  'cs',
  'da',
  'el',
  'fi',
  'he',
  'hu',
  'it',
  'ko',
  'nl',
  'no',
  'pl',
  'pt-PT',
  'ro',
  'sr',
  'sv',
  'tr',
  'uk',
  'vi',
  'zh-TW',
]

export const REGISTERED_LANGUAGES = [
  ...BUILT_IN_LANGUAGES,
  ...CROWDIN_LANGUAGES,
]

const delivered = import.meta.glob('../locales/*/common.json')

export const SUPPORTED_LANGUAGES = [
  ...BUILT_IN_LANGUAGES,
  ...CROWDIN_LANGUAGES.filter(
    (code) => `../locales/${code}/common.json` in delivered,
  ),
]
