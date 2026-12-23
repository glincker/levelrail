import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { cn } from '@/lib/utils'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import {
  usePublishedHosts,
  useUnpublishTunnel,
  type PublishChange,
} from '../../queries/tunnelPublish'
import PublishDialog from './PublishDialog'
import { publishErrorMessage } from './publishError'

/** Publish button and the hostnames this app already has on a tunnel. */
export function PublishSection({
  app,
  domains,
}: Readonly<{ app: string; domains?: string[] }>) {
  const { t } = useTranslation('tunnelPublish')
  const { t: tHub } = useTranslation('cloudflareHub')
  const published = usePublishedHosts(app).data?.published ?? []
  const unpublish = useUnpublishTunnel()
  const [open, setOpen] = useState(false)
  const [target, setTarget] = useState('')
  const [changes, setChanges] = useState<PublishChange[]>([])
  const [error, setError] = useState('')
  const fail = (e: unknown) => setError(publishErrorMessage(e, t, tHub))
  const stepUp = useHubStepUp('cloudflare', fail)

  const ask = (hostname: string) => {
    setTarget(hostname)
    setChanges([])
    setError('')
    unpublish.mutate(
      { app_id: app, hostname, dry_run: true },
      { onSuccess: (r) => setChanges(r.changes), onError: fail },
    )
  }
  const confirm = () => {
    setError('')
    void stepUp.run(async () => {
      await unpublish.mutateAsync({
        app_id: app,
        hostname: target,
        dry_run: false,
      })
      setTarget('')
    })
  }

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
                onClick={() => ask(p.hostname)}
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
      <ConfirmDialog
        open={target !== ''}
        onOpenChange={(next) => {
          if (!next) setTarget('')
        }}
        title={t('unpublish.title', { host: target })}
        description={t('unpublish.description')}
        consequences={changes.map(
          (c) => `${t(`action.${c.action}`)}: ${t(`change.${c.id}`)}`,
        )}
        confirmLabel={t('unpublish.action')}
        cancelLabel={t('cancel')}
        tone="destructive"
        pending={unpublish.isPending}
        confirmDisabled={changes.length === 0}
        error={error || null}
        onConfirm={confirm}
      />
      {stepUp.dialog}
    </section>
  )
}
