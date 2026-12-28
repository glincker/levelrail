import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  useDeleteSubmission,
  useSiteSubmissions,
  type SiteSubmission,
} from '../../queries/pagesSubmissions'
import { formatDateTime } from '@/lib/formatDate'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { useState } from 'react'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

const PREVIEW_CHARS = 80

function summary(s: SiteSubmission): string {
  const text = Object.entries(s.fields)
    .map(([k, v]) => `${k}: ${v}`)
    .join(' | ')
  return text.length > PREVIEW_CHARS
    ? `${text.slice(0, PREVIEW_CHARS)}...`
    : text
}

/** Newest form posts across the site's forms, with delete. */
export default function SiteFormsCard({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('pagesSites')
  const q = useSiteSubmissions(name)
  const del = useDeleteSubmission(name)
  const rows = q.data ?? []
  const [asking, setAsking] = useState<{ form: string; id: number } | null>(
    null,
  )
  const formNames = [...new Set(rows.map((s) => s.form))]

  return (
    <section
      aria-labelledby="pages-forms-title"
      className="space-y-2 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="pages-forms-title" className="text-sm font-semibold">
          {t('forms.title')}
        </h2>
        <div className="flex flex-wrap gap-1">
          {formNames.map((form) => (
            <Button
              key={form}
              size="xs"
              variant="outline"
              render={
                <a
                  href={`/api/v1/apps/${encodeURIComponent(name)}/forms/${encodeURIComponent(form)}/export`}
                  download
                />
              }
            >
              {t('forms.exportCsv', { form })}
            </Button>
          ))}
        </div>
      </div>
      {q.isPending ? <Skeleton className="h-12 w-full" /> : null}
      {q.isError ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{t('forms.failed')}</AlertDescription>
        </Alert>
      ) : null}
      {q.isSuccess && rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          <code>/_forms/&lt;name&gt;</code>
        </p>
      ) : null}
      {rows.length > 0 ? (
        <ul className="divide-y divide-border">
          {rows.map((s) => (
            <li
              key={`${s.form}-${s.id}`}
              className="flex items-center gap-3 py-1.5 text-sm"
            >
              <TruncatedText
                as="span"
                text={s.form}
                className="w-24 shrink-0 truncate font-medium"
              />
              {s.spam ? (
                <span
                  className="shrink-0 rounded bg-warning/15 px-1.5 py-0.5 text-xs text-warning"
                  title={s.spam_reason ?? t('forms.spam')}
                >
                  {s.spam_reason
                    ? t('forms.spamWhy', { reason: s.spam_reason })
                    : t('forms.spam')}
                </span>
              ) : null}
              <span className="min-w-0 flex-1 truncate text-muted-foreground">
                <ClipReveal text={summary(s)} />
                {summary(s)}
              </span>
              <time
                className="shrink-0 text-xs text-muted-foreground tabular-nums"
                dateTime={s.created_at}
              >
                {formatDateTime(new Date(s.created_at))}
              </time>
              <Button
                size="sm"
                variant="outline"
                disabled={del.isPending}
                aria-label={t('forms.delete', { form: s.form, id: s.id })}
                title={t('forms.deleteTip')}
                onClick={() => {
                  setAsking({ form: s.form, id: s.id })
                }}
              >
                {t('forms.remove')}
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        title={asking ? t('forms.delete', asking) : ''}
        description={t('forms.confirmDelete')}
        confirmLabel={t('forms.remove')}
        tone="destructive"
        onConfirm={() => {
          if (asking) del.mutate(asking)
          setAsking(null)
        }}
      />
    </section>
  )
}
