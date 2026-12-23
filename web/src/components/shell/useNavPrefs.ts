import { useEffect } from 'react'
import { NAV_PREFS_STORAGE_KEY, NAV_RECENT_STORAGE_KEY } from '@/lib/navConfig'
import { readRaw, useStoredRaw, writeRaw } from '@/lib/usage/localStore'

export { readRaw as readNavRaw, writeRaw as writeNavRaw }

const recentRaw = () => readRaw(NAV_RECENT_STORAGE_KEY)

export function useNavPrefsRaw() {
  return useStoredRaw(NAV_PREFS_STORAGE_KEY)
}

export function useNavRecentRaw() {
  return useStoredRaw(NAV_RECENT_STORAGE_KEY)
}

// Records an app, database or settings page visit; the matching code loads only then.
export function useRecordRecent(pathname: string) {
  useEffect(() => {
    if (/^\/(settings\/|migrate|domains|security)/.test(pathname)) {
      void import('@/lib/settingsRecent').then((m) => {
        const key = m.SETTINGS_RECENT_KEY
        const next = m.recordSettingsRecent(pathname, readRaw(key))
        if (next !== null) writeRaw(key, next)
      })
      return
    }
    if (!/^\/(apps|databases)\/[^/]/.test(pathname)) return
    void import('@/lib/navPrefs').then((m) => {
      const next = m.recordRecent(pathname, recentRaw())
      if (next !== null) writeRaw(NAV_RECENT_STORAGE_KEY, next)
    })
  }, [pathname])
}
