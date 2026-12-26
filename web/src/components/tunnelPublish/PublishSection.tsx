import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { usePublishedHosts } from '../../queries/tunnelPublish'
import PublishDialog from './PublishDialog'
import { useUnpublishFlow } from './useUnpublishFlow'

/** Publish button and the hostnames this app already has on a tunnel. */
export function PublishSection({
  app,
  domains,
}: Readonly<{ app: string; domains?: string[] }>) {
  const { t } = useTranslation('tunnelPublish')
  const published = usePublishedHosts(app).data?.published ?? []
  const { ask, dialog } = useUnpublishFlow()
  const [open, setOpen] = useState(false)

  return (
    <section
      aria-label={t('section.label')}
      className={cn(CARD_SURFACE, 'space-y-2 px-4 py-3 text-sm')}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-muted-foreground">{t('section.hint')}</p>
        <Button type="button" size="sm" onClick={() => setOpen(true)}>
          {t('publish')}
        </Button>
      </div>
      {published.length > 0 ? (
        <ul className="space-y-1">
          {published.map((p) => (
            <li
              key={p.hostname}
              className="flex flex-wrap items-center justify-between gap-2"
            >
              <a
                href={`https://${p.hostname}`}
                target="_blank"
                rel="noreferrer"
                className="font-mono break-all underline underline-offset-4"
              >
                {p.hostname}
              </a>
              <Button
                type="button"
                size="sm"
                variant="outline"
                aria-label={t('unpublish.actionFor', { host: p.hostname })}
                onClick={() => ask({ app_id: app, hostname: p.hostname })}
              >
                {t('unpublish.action')}
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      {open ? (
        <PublishDialog
          app={app}
          domains={domains}
          onClose={() => setOpen(false)}
        />
      ) : null}
      {dialog}
    </section>
  )
}
