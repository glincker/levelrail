import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import type { Domain } from '../../queries/domains'

const FIX = 'text-xs font-medium text-foreground underline'

/** The server's verdict: a link that works now, or why there is none. */
export function DomainReachCell({ domain }: { domain: Domain }) {
  const { t } = useTranslation('domains')
  if (domain.reachable_url) {
    return (
      <a
        href={domain.reachable_url}
        target="_blank"
        rel="noreferrer noopener"
        className={buttonVariants({ variant: 'outline', size: 'sm' })}
      >
        <ExternalLinkGlassIcon className="size-4" aria-hidden="true" />
        {t('page.reach.open')}
      </a>
    )
  }
  const reason = domain.reachable_reason
  if (!reason) return null
  return (
    <p className="flex flex-wrap items-center gap-x-1.5 text-xs text-tone-warning">
      <span>{t(`page.reach.${reason}.text`)}</span>
      {reason === 'stopped' && domain.service_name ? (
        <Link
          to="/apps/$name"
          params={{ name: domain.service_name }}
          className={FIX}
        >
          {t('page.reach.stopped.action')}
        </Link>
      ) : (
        <Link
          to="/domains/$domain"
          params={{ domain: domain.domain }}
          search={{ app: domain.service_name }}
          className={FIX}
        >
          {t(`page.reach.${reason}.action`)}
        </Link>
      )}
    </p>
  )
}

// ref: e3c75b76b32c
