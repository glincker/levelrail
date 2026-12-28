import { useTranslation } from 'react-i18next'
import { brandSurfaceClass } from '@/lib/engineBrand'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { APP_ICON_CHOICES } from '../../lib/appIcons'
import { useUpdateApp } from '../../queries/apps'
import { BrandIcon } from '../BrandIcon'
import type { AppDetail } from '../../types/appDetail'

const TILE =
  'flex size-9 items-center justify-center rounded-md border text-xs transition-colors hover:bg-muted focus-visible:outline-2 focus-visible:outline-ring disabled:opacity-50'

export function AppIconPicker({ app }: { app: AppDetail }) {
  const { t } = useTranslation('appRows', { keyPrefix: 'icon' })
  const update = useUpdateApp(app.name, { inlineError: true })
  const current = app.icon ?? ''

  const choose = (icon: string) => {
    if (icon === current) return
    update.mutate(
      { name: app.name, icon },
      {
        onSuccess: () => toast.add({ title: t('saved'), type: 'success' }),
        onError: () => toast.add({ title: t('errorTitle'), type: 'error' }),
      },
    )
  }

  return (
    <section
      aria-labelledby="app-icon-title"
      className="rounded-md border border-border px-3 py-3"
    >
      <h3 id="app-icon-title" className="text-sm font-medium text-foreground">
        {t('title')}
      </h3>
      <p className="mt-1 text-xs text-muted-foreground">{t('hint')}</p>
      <div
        role="group"
        aria-label={t('label')}
        className="mt-3 flex flex-wrap gap-2"
      >
        <button
          type="button"
          aria-pressed={current === ''}
          disabled={update.isPending}
          onClick={() => choose('')}
          className={cn(
            TILE,
            current === ''
              ? 'border-state-accent bg-state-selected'
              : 'border-border',
          )}
        >
          {t('none')}
        </button>
        {APP_ICON_CHOICES.map((name) => (
          <button
            key={name}
            type="button"
            aria-label={t('choose', { name })}
            aria-pressed={current === name}
            disabled={update.isPending}
            onClick={() => choose(name)}
            className={cn(
              TILE,
              current === name
                ? 'border-state-accent bg-state-selected'
                : 'border-border',
            )}
          >
            <BrandIcon
              name={name}
              className={cn('size-5', brandSurfaceClass(name))}
            />
          </button>
        ))}
      </div>
    </section>
  )
}
