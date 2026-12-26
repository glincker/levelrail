import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { formatDate } from '@/lib/formatDate'

/** ReleaseNotesLink is the page's only link to the full notes. */
export function ReleaseNotesLink({
  url,
  label,
}: {
  url: string
  label: string
}) {
  return (
    <a
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      className="inline-flex items-center gap-1 rounded-sm text-xs text-brand underline-offset-4 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring"
    >
      {label}
      <ExternalLinkGlassIcon aria-hidden="true" className="size-3.5" />
    </a>
  )
}

/** UpdateChanges is the short version of the release notes: a few lines and one link to the rest. */
export function UpdateChanges({
  highlights,
  published,
  url,
}: {
  highlights: string[]
  published?: string
  url: string | null
}) {
  const { t } = useTranslation('updates')
  return (
    <section
      aria-label={t('quick.rows.notes')}
      className="space-y-2 border-t border-foreground/8 pt-4"
    >
      <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
        <h3 className="text-sm font-medium">{t('quick.rows.notes')}</h3>
        {published ? (
          <span className="text-xs text-muted-foreground">
            {t('quick.released', { date: formatDate(published) })}
          </span>
        ) : null}
        {url ? (
          <span className="sm:ml-auto">
            <ReleaseNotesLink url={url} label={t('status.viewNotes')} />
          </span>
        ) : null}
      </div>
      <ul className="grid gap-x-6 gap-y-1 text-sm text-muted-foreground md:grid-cols-2">
        {highlights.map((line) => (
          <li key={line} className="flex min-w-0 gap-2">
            <span
              aria-hidden="true"
              className="mt-2 size-1 shrink-0 rounded-full bg-brand"
            />
            <span className="min-w-0 break-words">{line}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}
