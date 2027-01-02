import { CreditCardGlassIcon, ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button, buttonVariants } from '@/components/ui/button'
import { CARD_URL } from '../../queries/instabox'

/** InstaBox creates no box for an account without a card on file. */
export function CardRequired({
  onRetry,
  retrying = false,
  retryLabel,
  refused = false,
  url = CARD_URL,
}: {
  onRetry?: () => void
  retrying?: boolean
  retryLabel?: string
  /** A command was just turned down for this reason. */
  refused?: boolean
  url?: string
}) {
  const t = useUntypedNamespaceT('instabox')
  return (
    <div
      role="alert"
      className="flex flex-col gap-4 rounded-element border border-tone-warning-border bg-tone-warning-soft p-4 sm:flex-row"
    >
      <CreditCardGlassIcon
        aria-hidden="true"
        className="size-9 shrink-0 text-tone-warning"
      />
      <div className="min-w-0 space-y-3">
        <div className="space-y-1">
          <p className="font-semibold text-balance">{t('card.title')}</p>
          <p className="max-w-prose text-sm text-pretty text-muted-foreground">
            {t('card.body')}
          </p>
          {refused ? (
            <p className="text-sm text-pretty">{t('card.nothingRan')}</p>
          ) : null}
        </div>
        <div className="flex flex-wrap gap-2">
          <a
            href={url.startsWith('https://') ? url : CARD_URL}
            target="_blank"
            rel="noreferrer"
            className={buttonVariants({ size: 'sm' })}
          >
            {t('card.action')}
            <ExternalLinkGlassIcon aria-hidden="true" />
          </a>
          {onRetry ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={retrying}
              onClick={onRetry}
            >
              {retryLabel ?? t('retry')}
            </Button>
          ) : null}
        </div>
      </div>
    </div>
  )
}

// ref: 87a348c87ccd
