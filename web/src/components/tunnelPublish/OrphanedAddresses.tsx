import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { useOrphanedHosts } from '../../queries/tunnelPublish'
import { useUnpublishFlow } from './useUnpublishFlow'

/** Tunnel addresses nothing serves any more; renders nothing when there are none. */
export function OrphanedAddresses() {
  const { t } = useTranslation('tunnelPublish')
  const orphans = useOrphanedHosts().data?.published ?? []
  const { ask, dialog } = useUnpublishFlow()

  return (
    <>
      {orphans.length > 0 ? (
        <section
          aria-label={t('orphans.title')}
          className={cn(CARD_SURFACE, 'space-y-2 px-4 py-3 text-sm')}
        >
          <h2 className="font-medium">{t('orphans.title')}</h2>
          <p className="text-muted-foreground">{t('orphans.hint')}</p>
          <ul className="space-y-1">
            {orphans.map((p) => (
              <li
                key={p.hostname}
                className="flex flex-wrap items-center justify-between gap-2"
              >
                <span className="font-mono break-all">{p.hostname}</span>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  aria-label={t('orphans.removeFor', { host: p.hostname })}
                  onClick={() => ask(p)}
                >
                  {t('orphans.remove')}
                </Button>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      {dialog}
    </>
  )
}

// ref: e656f288da7d
