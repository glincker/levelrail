import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { ApiError } from '../../lib/apiError'
import {
  ownCertsQueryOptions,
  useRemoveOwnCert,
  type OwnCert,
} from '../../queries/tlsLibrary'
import { CertRequestPanel } from './CertRequestPanel'
import { OwnCertCoverageCard } from './OwnCertCoverageCard'
import { wildcardFirst } from './ownCertNames'
import { OwnCertUploadDialog } from './OwnCertUploadDialog'
import { OwnCertVersionsDialog } from './OwnCertVersionsDialog'
import { formatDay } from './trustedCaDates'

type Action = 'replace' | 'versions' | 'remove'

function CertTable({
  items,
  onAction,
}: {
  items: OwnCert[]
  onAction: (action: Action, cert: OwnCert) => void
}) {
  const { t, i18n } = useTranslation('ownCerts')
  return (
    <div className="overflow-x-auto rounded-lg border border-border bg-card">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('columns.name')}</TableHead>
            <TableHead>{t('columns.names')}</TableHead>
            <TableHead>{t('columns.issuer')}</TableHead>
            <TableHead>{t('columns.expires')}</TableHead>
            <TableHead>{t('columns.version')}</TableHead>
            <TableHead>{t('columns.hosts')}</TableHead>
            <TableHead>
              <span className="sr-only">{t('columns.actions')}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((c) => {
            const names = wildcardFirst(c.sans ?? []).join(', ')
            const hosts = c.served_hosts ?? []
            return (
              <TableRow key={c.id}>
                <TableCell className="font-medium">
                  {c.name}
                  {c.status === 'expired' ? (
                    <Badge variant="destructive" className="ml-1.5">
                      {t('expired')}
                    </Badge>
                  ) : null}
                </TableCell>
                <TableCell className="max-w-48 truncate" title={names}>
                  {names}
                </TableCell>
                <TableCell className="max-w-36 truncate" title={c.issuer}>
                  {c.issuer}
                </TableCell>
                <TableCell>
                  {formatDay(c.not_after, i18n.language)}
                  <span
                    className={cn(
                      'block text-xs',
                      c.expired ? 'text-tone-danger' : 'text-muted-foreground',
                    )}
                  >
                    {c.expired
                      ? c.status === 'expired'
                        ? null
                        : t('expired')
                      : t('daysLeft', { count: c.days_left })}
                  </span>
                </TableCell>
                <TableCell className="tabular-nums">
                  {c.active_version}
                </TableCell>
                <TableCell className="tabular-nums" title={hosts.join(', ')}>
                  {hosts.length}
                </TableCell>
                <TableCell>
                  <div className="flex flex-wrap justify-end gap-1">
                    {(['replace', 'versions', 'remove'] as const).map((a) => (
                      <Button
                        key={a}
                        size="sm"
                        variant="outline"
                        writeAction={a !== 'versions'}
                        aria-label={t(`actions.${a}Label`, { name: c.name })}
                        onClick={() => {
                          onAction(a, c)
                        }}
                      >
                        {t(`actions.${a}`)}
                      </Button>
                    ))}
                  </div>
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}

export function OwnCertPanel() {
  const { t } = useTranslation('ownCerts')
  const list = useQuery(ownCertsQueryOptions())
  const remove = useRemoveOwnCert()
  const [open, setOpen] = useState<{
    action: Action | 'upload'
    cert: OwnCert | null
  } | null>(null)
  const readOnly = list.error instanceof ApiError && list.error.status === 403
  const items = list.data?.items ?? []
  const close = () => {
    setOpen(null)
    remove.reset()
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">{t('offline')}</p>
        {list.isSuccess ? (
          <Button
            writeAction
            onClick={() => {
              setOpen({ action: 'upload', cert: null })
            }}
          >
            {t('upload.open')}
          </Button>
        ) : null}
      </div>
      {readOnly ? (
        <p className="rounded-lg border border-border bg-card px-4 py-3 text-sm">
          {t('readOnly')}
        </p>
      ) : list.isPending ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('loading')}
        </p>
      ) : list.isError ? (
        <div role="alert" className="flex flex-wrap items-center gap-3">
          <span className="text-sm text-tone-danger">{t('loadError')}</span>
          <Button
            size="sm"
            variant="outline"
            onClick={() => void list.refetch()}
          >
            {t('retry')}
          </Button>
        </div>
      ) : (
        <>
          {items.length === 0 ? (
            <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
              {t('empty')}
            </p>
          ) : (
            <CertTable
              items={items}
              onAction={(action, cert) => {
                setOpen({ action, cert })
              }}
            />
          )}
          <CertRequestPanel />
          <OwnCertCoverageCard />
        </>
      )}
      <OwnCertUploadDialog
        open={open?.action === 'upload' || open?.action === 'replace'}
        target={open?.action === 'replace' ? open.cert : null}
        onOpenChange={(next) => {
          if (!next) close()
        }}
      />
      <OwnCertVersionsDialog
        cert={open?.action === 'versions' ? open.cert : null}
        onClose={close}
      />
      <ConfirmDialog
        open={open?.action === 'remove'}
        onOpenChange={(next) => {
          if (!next) close()
        }}
        tone="destructive"
        title={t('remove.title', { name: open?.cert?.name ?? '' })}
        description={t('remove.description')}
        confirmLabel={t('actions.remove')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (!open?.cert) return
          remove.mutate(open.cert.id, {
            onSuccess: () => {
              toast.add({ title: t('remove.done'), type: 'success' })
              close()
            },
          })
        }}
      />
    </div>
  )
}

// ref: de992174621b
