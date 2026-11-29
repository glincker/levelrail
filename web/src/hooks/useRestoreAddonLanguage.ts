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

/** Switches once to the saved add-on language after the installed list loads; English stays until then. */
export function useRestoreAddonLanguage(): void {
  const { i18n } = useTranslation('common')
  const { data: list } = useAddons()
  const { data: prefs } = useQuery(preferencesQueryOptions())
  const applied = useRef('')
  const account = prefs?.language ?? ''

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
