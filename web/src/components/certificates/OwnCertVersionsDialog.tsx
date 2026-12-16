import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { toast } from '@/components/ui/toast'
import {
  ownCertVersionsQueryOptions,
  useRollbackOwnCert,
  type OwnCert,
} from '../../queries/tlsLibrary'
import { formatDay } from './trustedCaDates'

function Versions({ cert }: { cert: OwnCert }) {
  const { t, i18n } = useTranslation('ownCerts')
  const list = useQuery(ownCertVersionsQueryOptions(cert.id))
  const rollback = useRollbackOwnCert(cert.id)
  if (list.isPending) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('loading')}
      </p>
    )
  }
  if (list.isError) {
    return (
      <p role="alert" className="text-sm text-tone-danger">
        {t('loadError')}
      </p>
    )
  }
  return (
    <div className="space-y-2">
      {rollback.isError ? (
        <p role="alert" className="text-sm text-tone-danger">
          {rollback.error.message}
        </p>
      ) : null}
      <ul className="divide-y divide-border">
        {(list.data.versions ?? []).map((v) => (
          <li
            key={v.version}
            className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm"
          >
            <span className="font-medium">
              {t('versions.number', { version: v.version })}
            </span>
            <span className="text-muted-foreground">
              {t('versions.expires', {
                date: formatDay(v.not_after, i18n.language),
              })}
              {v.expired ? ` (${t('expired')})` : ''}
            </span>
            <span className="font-mono text-xs" title={v.fingerprint}>
              {v.fingerprint.slice(0, 16)}
            </span>
            {v.active ? (
              <span className="text-tone-success">{t('versions.active')}</span>
            ) : (
              <Button
                size="sm"
                variant="outline"
                writeAction
                disabled={v.expired || rollback.isPending}
                aria-label={t('versions.rollbackLabel', { version: v.version })}
                onClick={() => {
                  rollback.mutate(v.version, {
                    onSuccess: () => {
                      toast.add({
                        title: t('versions.rolledBack', {
                          version: v.version,
                        }),
                        type: 'success',
                      })
                    },
                  })
                }}
              >
                {t('versions.rollback')}
              </Button>
            )}
          </li>
        ))}
      </ul>
    </div>
  )
}

export function OwnCertVersionsDialog({
  cert,
  onClose,
}: {
  cert: OwnCert | null
  onClose: () => void
}) {
  const { t } = useTranslation('ownCerts')
  return (
    <Dialog
      open={cert !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>
            {t('versions.title', { name: cert?.name ?? '' })}
          </DialogTitle>
          <DialogDescription>{t('versions.description')}</DialogDescription>
        </DialogHeader>
        {cert ? <Versions cert={cert} /> : null}
      </DialogContent>
    </Dialog>
  )
}

// ref: 1c55e88114af
