import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { useControlPlaneDrBackups } from '../queries/controlPlaneDr'
import { formatBytes } from '../lib/format'
import { formatDateTime } from '@/lib/formatDate'

const SHOWN = 20

// Listing reads the bucket, so it only runs once asked for.
export function ControlPlaneDrOffsite() {
  const { t } = useTranslation('controlPlaneReplica')
  const [open, setOpen] = useState(false)
  const list = useControlPlaneDrBackups(open)
  const newest = [...(list.data ?? [])]
    .sort((a, b) => b.created_at.localeCompare(a.created_at))
    .slice(0, SHOWN)

  return (
    <section
      className="space-y-2 border-t border-border pt-4"
      aria-label={t('offsite.title')}
    >
      <Button
        type="button"
        size="sm"
        variant="outline"
        aria-expanded={open}
        onClick={() => {
          setOpen((v) => !v)
        }}
      >
        {open ? t('offsite.hide') : t('offsite.show')}
      </Button>
      {!open ? null : list.isPending ? (
        <p className="text-sm text-muted-foreground">{t('offsite.loading')}</p>
      ) : list.isError ? (
        <Banner
          variant="critical"
          title={t('offsite.failed', { error: list.error.message })}
          action={
            <Button
              type="button"
              size="sm"
              onClick={() => {
                void list.refetch()
              }}
            >
              {t('offsite.retry')}
            </Button>
          }
        />
      ) : newest.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('offsite.empty')}</p>
      ) : (
        <>
          <p className="text-xs text-muted-foreground">
            {t('offsite.count', { count: newest.length })}
          </p>
          <ul className="divide-y divide-border text-sm">
            {newest.map((b) => (
              <li
                key={b.key}
                className="flex flex-wrap items-baseline justify-between gap-x-3 py-1.5"
              >
                <span className="min-w-0 font-mono text-xs break-all">
                  {b.key}
                </span>
                <span className="text-xs text-muted-foreground">
                  {formatDateTime(new Date(b.created_at))},{' '}
                  {formatBytes(b.size_bytes)}
                  {b.complete ? null : (
                    <span className="text-destructive">
                      {' '}
                      {t('offsite.incomplete')}
                    </span>
                  )}
                </span>
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  )
}

// ref: 9c4054c26410
