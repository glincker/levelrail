import { useTranslation } from 'react-i18next'
import { addonLocales, registerLanguages } from '../i18n/addons'
import { SUPPORTED_LANGUAGES } from '../i18n/supported'
import { useAddons } from '../queries/addons'

/** Codes of installed add-on languages that are not bundled; empty while add-ons are off, loading or not needed yet. */
export function useAddonLanguages(needed = true): ReadonlySet<string> {
  const { i18n } = useTranslation('common')
  const { data } = useAddons(needed)
  const extra = addonLocales(data ?? null).filter(
    (c) => !SUPPORTED_LANGUAGES.includes(c),
  )
  registerLanguages(i18n, extra)
  return new Set(extra)
}
