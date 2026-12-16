import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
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
import { useAbilities } from '../../hooks/useAbilities'
import { ApiError } from '../../lib/apiError'
import {
  TRUST_BUNDLE_URL,
  trustedCasQueryOptions,
  useRemoveTrustedCa,
  type TrustedCa,
} from '../../queries/trustedCas'
import { AddTrustedCaDialog } from './AddTrustedCaDialog'
import { daysLeft, formatDay } from './trustedCaDates'
import { TrustSettingsCard } from './TrustSettingsCard'

function CaTable({
  anchors,
  onRemove,
}: {
  anchors: TrustedCa[]
  onRemove: (ca: TrustedCa) => void
}) {
  const { t, i18n } = useTranslation('trustedCas')
  return (
    <div className="overflow-x-auto rounded-lg border border-border bg-card">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>{t('columns.name')}</TableHead>
            <TableHead>{t('columns.subject')}</TableHead>
            <TableHead>{t('columns.fingerprint')}</TableHead>
            <TableHead>{t('columns.expires')}</TableHead>
            <TableHead>{t('columns.addedBy')}</TableHead>
            <TableHead>
              <span className="sr-only">{t('columns.actions')}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {anchors.map((ca) => {
            const days = daysLeft(ca.not_after)
            return (
              <TableRow key={ca.id}>
                <TableCell className="font-medium">{ca.name}</TableCell>
                <TableCell className="max-w-64 truncate" title={ca.subject}>
                  {ca.subject}
                </TableCell>
                <TableCell className="font-mono text-xs" title={ca.fingerprint}>
                  {ca.fingerprint.slice(0, 16)}
                </TableCell>
                <TableCell>
                  {formatDay(ca.not_after, i18n.language)}
                  <span
                    className={cn(
                      'block text-xs',
                      days < 0 ? 'text-tone-danger' : 'text-muted-foreground',
                    )}
                  >
                    {days < 0 ? t('expired') : t('daysLeft', { count: days })}
                  </span>
                </TableCell>
                <TableCell>{ca.created_by}</TableCell>
                <TableCell className="text-right">
                  <Button
                    size="sm"
                    variant="outline"
                    writeAction
                    aria-label={t('remove.label', { name: ca.name })}
                    onClick={() => {
                      onRemove(ca)
                    }}
                  >
                    {t('remove.action')}
                  </Button>
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}

export function TrustedCaPanel() {
  const { t } = useTranslation('trustedCas')
  const list = useQuery(trustedCasQueryOptions())
  const remove = useRemoveTrustedCa()
  const canDownload = useAbilities().can('read:sensitive')
  const [adding, setAdding] = useState(false)
  const [removing, setRemoving] = useState<TrustedCa | null>(null)
  const readOnly = list.error instanceof ApiError && list.error.status === 403
  const anchors = list.data?.anchors ?? []

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-end gap-2">
        {canDownload ? (
          <Button
            variant="outline"
            render={<a href={TRUST_BUNDLE_URL} download="ca-bundle.pem" />}
            nativeButton={false}
          >
            {t('download')}
          </Button>
        ) : null}
        {list.isSuccess ? (
          <Button
            writeAction
            onClick={() => {
              setAdding(true)
            }}
          >
            {t('add.open')}
          </Button>
        ) : null}
      </div>
      {readOnly ? (
        <p className="rounded-lg border border-border bg-card px-4 py-3 text-sm">
          {t('readOnly')}
        </p>
      ) : (
        <>
          <TrustSettingsCard />
          {list.isPending ? (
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
          ) : anchors.length === 0 ? (
            <p className="rounded-lg border border-dashed border-border px-4 py-6 text-center text-sm text-muted-foreground">
              {t('empty')}
            </p>
          ) : (
            <CaTable anchors={anchors} onRemove={setRemoving} />
          )}
        </>
      )}
      <AddTrustedCaDialog open={adding} onOpenChange={setAdding} />
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (open) return
          setRemoving(null)
          remove.reset()
        }}
        tone="destructive"
        title={t('remove.title', { name: removing?.name ?? '' })}
        description={t('remove.description')}
        confirmLabel={t('remove.action')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (!removing) return
          remove.mutate(removing.id, {
            onSuccess: () => {
              toast.add({ title: t('remove.done'), type: 'success' })
              setRemoving(null)
            },
          })
        }}
      />
    </div>
  )
}

// ref: 3c619927a92e
