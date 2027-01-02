import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { LoadError } from '@/components/LoadError'
import { ListFilterInput } from '@/components/ListFilterInput'
import { useListFilter } from '@/components/useListFilter'
import { downloadCsv } from '@/lib/csvExport'
import {
  STATUS_SUBSCRIBERS_EXPORT_URL,
  useDeleteStatusSubscriber,
  useStatusSubscribers,
} from '../queries/statusPage'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Mailing list of the public status page: count, CSV export and removal.
export function StatusSubscribersCard() {
  const { t } = useTranslation('statusPage')
  const { data, isLoading, error, refetch } = useStatusSubscribers()
  const del = useDeleteStatusSubscriber()
  const [removing, setRemoving] = useState<{
    id: string
    email: string
  } | null>(null)
  const filter = useListFilter(data?.subscribers ?? [], (s) => s.email)
  const statusLabel = (status: string) =>
    status === 'confirmed'
      ? t('subscribers.confirmed')
      : t('subscribers.pending')
  const exportShown = () =>
    downloadCsv('status-subscribers.csv', [
      [t('subscribers.email'), t('subscribers.status')],
      ...filter.shown.map((s) => [s.email, statusLabel(s.status)]),
    ])
  if (isLoading) return <ListSkeleton rows={2} />
  if (error) {
    return (
      <LoadError
        title={t('subscribers.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (!data) return null
  const note = !data.enabled
    ? t('subscribers.off')
    : !data.mail_ready
      ? t('subscribers.noMail')
      : t('subscribers.intro')
  return (
    <section className="mt-6 space-y-3 rounded-lg border border-border p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold text-foreground">
            {t('subscribers.title')}
          </h3>
          <p className="text-xs text-muted-foreground">{note}</p>
        </div>
        <div className="flex items-center gap-3">
          <span className="text-sm text-foreground">
            {t('subscribers.count', {
              confirmed: data.confirmed,
              pending: data.pending,
            })}
          </span>
          {filter.query.trim() ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={filter.shown.length === 0}
              onClick={exportShown}
            >
              {t('subscribers.exportShown')}
            </Button>
          ) : (
            <a
              href={STATUS_SUBSCRIBERS_EXPORT_URL}
              download
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {t('subscribers.export')}
            </a>
          )}
        </div>
      </div>
      {filter.filterable || filter.query ? (
        <ListFilterInput
          value={filter.query}
          onChange={filter.setQuery}
          matched={filter.shown.length}
        />
      ) : null}
      {data.subscribers.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('subscribers.empty')}
        </p>
      ) : (
        <ul className="max-h-48 divide-y divide-border overflow-y-auto">
          {filter.shown.map((s) => (
            <li
              key={s.id}
              className="flex items-center justify-between gap-2 py-1.5"
            >
              <TruncatedText
                as="span"
                text={s.email}
                className="truncate text-sm"
              />
              <span className="flex items-center gap-2">
                <Badge variant={s.status === 'confirmed' ? 'success' : 'muted'}>
                  {statusLabel(s.status)}
                </Badge>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  aria-label={t('subscribers.remove', { email: s.email })}
                  disabled={del.isPending}
                  onClick={() => setRemoving(s)}
                >
                  <TrashGlassIcon size="1.2em" aria-hidden="true" />
                </Button>
              </span>
            </li>
          ))}
        </ul>
      )}
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRemoving(null)
            del.reset()
          }
        }}
        title={t('subscribers.confirmTitle', { email: removing?.email ?? '' })}
        description={t('subscribers.confirmBody')}
        confirmLabel={t('subscribers.confirmAction')}
        tone="destructive"
        pending={del.isPending}
        error={del.isError ? del.error.message : null}
        onConfirm={() => {
          if (!removing?.id) return
          del.mutate(removing?.id, {
            onSuccess: () => {
              setRemoving(null)
            },
          })
        }}
      />
    </section>
  )
}

// ref: f57c724806c3
