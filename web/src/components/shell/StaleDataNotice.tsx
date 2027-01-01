import { useTranslation } from 'react-i18next'
import { WifiOffGlassIcon } from '@thesvg/ui-react'
import { ShellNotice } from './banners/ShellNotice'
import { useNow } from '../../hooks/useNow'

/** Says how old the lists are while the live stream is silent. */
export function StaleDataNotice({ since }: Readonly<{ since: number }>) {
  const { t } = useTranslation('common', { useSuspense: false })
  const now = useNow()
  return (
    <ShellNotice
      kind="staleData"
      tone="warning"
      icon={<WifiOffGlassIcon />}
      text={t('shell.banner.stale', {
        n: Math.max(0, Math.round((now - since) / 1000)),
      })}
    />
  )
}

// ref: b84bb0ebd931
