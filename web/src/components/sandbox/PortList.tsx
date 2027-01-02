import { useState } from 'react'
import { XGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useClosePort, useOpenedPorts } from '../../queries/instabox'

export function PortList({
  account,
  box,
  canWrite,
}: {
  account: string
  box: string
  canWrite: boolean
}) {
  const t = useUntypedNamespaceT('instabox')
  const ports = useOpenedPorts(account, box)
  const close = useClosePort(account, box)
  const [doomed, setDoomed] = useState<number | null>(null)
  const dismiss = () => {
    setDoomed(null)
    close.reset()
  }
  if (!ports?.length) return null
  return (
    <div className="space-y-2">
      <h4 className="text-sm font-medium">{t('port.opened')}</h4>
      <ul className="space-y-1.5 text-sm">
        {ports.map((p) => (
          <li key={p.port} className="flex flex-wrap items-center gap-2">
            <span className="font-mono tabular-nums">{p.port}</span>
            <Badge variant={p.access === 'public' ? 'warning' : 'muted'}>
              {t(p.access === 'public' ? 'port.public' : 'port.private')}
            </Badge>
            {p.access === 'public' && /^https?:\/\//.test(p.url) ? (
              <a
                href={p.url}
                target="_blank"
                rel="noreferrer"
                className="min-w-0 break-all underline underline-offset-2"
              >
                {p.url}
              </a>
            ) : (
              <span className="text-muted-foreground">
                {t('port.linkShownOnce')}
              </span>
            )}
            <Button
              type="button"
              size="xs"
              variant="outline"
              className="ml-auto"
              disabled={!canWrite}
              aria-label={t('port.closeLabel', { port: p.port })}
              onClick={() => {
                setDoomed(p.port)
              }}
            >
              <XGlassIcon aria-hidden="true" />
              {t('port.closeAction')}
            </Button>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={doomed !== null}
        onOpenChange={(open) => {
          if (!open) dismiss()
        }}
        tone="destructive"
        title={t('port.closeTitle')}
        consequences={
          doomed === null ? [] : [t('port.closeBody', { port: doomed })]
        }
        confirmLabel={t('port.closeConfirm')}
        pending={close.isPending}
        error={close.error?.message}
        onConfirm={() => {
          if (doomed !== null) close.mutate(doomed, { onSuccess: dismiss })
        }}
      />
    </div>
  )
}

// ref: 0f588bd6449b
