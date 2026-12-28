import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { WifiOffGlassIcon } from '@thesvg/ui-react'
import { ShellNotice } from './banners/ShellNotice'

/** Says how old the lists are while the live stream is silent. */
export function StaleDataNotice({ since }: Readonly<{ since: number }>) {
  const { t } = useTranslation('common', { useSuspense: false })
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = setInterval(() => {
      setNow(Date.now())
    }, 1000)
    return () => {
      clearInterval(timer)
    }
  }, [])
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
