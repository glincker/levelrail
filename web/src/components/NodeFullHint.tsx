import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { isNodeFullError } from '../lib/nodeFull'

// The way out of a refused deploy, shown beside the server's own message.
export function NodeFullHint({ error }: Readonly<{ error: unknown }>) {
  const { t } = useTranslation('templates')
  if (!isNodeFullError(error)) return null
  return (
    <span className="mt-2 flex flex-wrap items-center gap-2">
      <Link
        to="/storage"
        search={{ drawer: 'cleanup' }}
        className={buttonVariants({ variant: 'outline', size: 'sm' })}
      >
        {t('nodeFull.freeDisk')}
      </Link>
      <span className="text-xs text-muted-foreground">
        {t('nodeFull.scope')}
      </span>
    </span>
  )
}

// ref: ddecd6b64b76
