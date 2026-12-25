import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { SparklesGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useMeOnboarding, useSetOnboarding } from '../../queries/meOnboarding'
import { FLOATING_CARD } from '../dashboard/cardStyle'

/** WhatsNewCard offers guided setup once to an account older than it; the server remembers when it is dismissed or finished. */
export function WhatsNewCard() {
  const { t } = useTranslation('onboarding')
  const { data } = useMeOnboarding()
  const save = useSetOnboarding()
  const root = useIsRoot()
  if (data?.card !== 'whats_new') return null
  const dismiss = () =>
    save.mutate(
      { state: 'dismissed' },
      {
        onError: () => toast.add({ title: t('errors.save'), type: 'error' }),
      },
    )
  return (
    <section
      aria-label={t('whatsNew.title')}
      className={cn(
        FLOATING_CARD,
        'flex flex-wrap items-center gap-x-4 gap-y-2 px-3 py-2 sm:px-4',
      )}
    >
      <SparklesGlassIcon
        aria-hidden="true"
        className="size-6 shrink-0 text-brand"
      />
      <div className="min-w-0 flex-1 basis-56">
        <h2 className="text-sm font-semibold">{t('whatsNew.title')}</h2>
        <p className="text-sm text-pretty text-muted-foreground">
          {t(root ? 'whatsNew.body' : 'card.body')}
        </p>
      </div>
      <span className="ml-auto flex items-center gap-1">
        <Link to="/welcome" className={buttonVariants({ size: 'sm' })}>
          {t(data.state === 'not_started' ? 'whatsNew.open' : 'card.resume')}
        </Link>
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-label={t('card.dismiss')}
          title={t('card.dismiss')}
          disabled={save.isPending}
          onClick={dismiss}
        >
          <XGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
      </span>
    </section>
  )
}

// ref: 481cb5b4ca09
