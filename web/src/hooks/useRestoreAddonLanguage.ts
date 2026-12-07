import { useEffect, useRef } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { addonLocales, registerLanguages } from '../i18n/addons'
import { SUPPORTED_LANGUAGES } from '../i18n/supported'
import {
  pickAddonLanguage,
  readAddonLanguage,
} from '../lib/addonLanguageRestore'
import { preferencesQueryOptions } from '../queries/accountSelf'
import { useAddons } from '../queries/addons'

function wantsAddonLanguage(code: string): boolean {
  if (!code) return false
  const want = code.toLowerCase()
  return !SUPPORTED_LANGUAGES.some((c) => c.toLowerCase() === want)
}

/** Switches once to the saved add-on language after the installed list loads; English stays until then. */
export function useRestoreAddonLanguage(): void {
  const { i18n } = useTranslation('common')
  const { data: prefs } = useQuery(preferencesQueryOptions())
  const account = prefs?.language ?? ''
  // pickAddonLanguage only ever picks a code outside the bundled set, so skip the list otherwise.
  const { data: list } = useAddons(
    wantsAddonLanguage(account) || wantsAddonLanguage(readAddonLanguage()),
  )
  const applied = useRef('')

  useEffect(() => {
    if (!list) return
    const installed = addonLocales(list).filter(
      (c) => !SUPPORTED_LANGUAGES.includes(c),
    )
    const target = pickAddonLanguage({
      account,
      stored: readAddonLanguage(),
      installed,
      current: i18n.language,
    })
    if (!target || applied.current === target) return
    applied.current = target
    registerLanguages(i18n, installed)
    void i18n.changeLanguage(target)
  }, [list, account, i18n])
}
