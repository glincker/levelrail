import { useTranslation } from 'react-i18next'
import type { Platform } from '../lib/clientPlatform'

/** usePlatformText gives the plain line, such as "Mac, Apple silicon". */
export function usePlatformText() {
  const { t } = useTranslation('common', { useSuspense: false })
  return (p: Platform): string => {
    const os = t(`platform.os.${p.os}`)
    const line = p.arch
      ? t('platform.line', { os, arch: t(`platform.arch.${p.arch}`) })
      : os
    return p.version
      ? `${line} · ${t('platform.cliVersion', { version: p.version })}`
      : line
  }
}

// ref: 13be7a2822c9
