import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { getSlowLoadHintMs } from '../../lib/slowLoadHint'
import { Button } from './button'

/** Appears once a pending page has waited past the server-set delay; Retry and Cancel act on the active queries. */
export function SlowLoadHint({ what }: { what?: string }) {
  const { t } = useTranslation('common')
  const qc = useQueryClient()
  const [show, setShow] = useState(false)
  useEffect(() => {
    const id = window.setTimeout(() => {
      setShow(true)
    }, getSlowLoadHintMs())
    return () => {
      window.clearTimeout(id)
    }
  }, [])
  if (!show) return null
  return (
    <div
      role="status"
      className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground"
    >
      <span>{t('slowLoad.message', { what: what ?? t('slowLoad.page') })}</span>
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          void qc.refetchQueries({ type: 'active' })
        }}
      >
        {t('slowLoad.retry')}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => {
          void qc.cancelQueries({ type: 'active' })
        }}
      >
        {t('slowLoad.cancel')}
      </Button>
      <Link to="/settings/system-status" className="underline">
        {t('slowLoad.health')}
      </Link>
    </div>
  )
}

// ref: 8b37e77cebb7
