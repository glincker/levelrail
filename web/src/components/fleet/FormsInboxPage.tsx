import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { InboxGlassIcon } from '@thesvg/ui-react'
import { useFleetSubmissions } from '@/queries/forms'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { FanOutPage } from './FanOutPage'

export function FormsInboxPage() {
  const { t, i18n } = useTranslation('formsPage')
  const { apps, submissions, denied, state } = useFleetSubmissions()
  const time = new Intl.DateTimeFormat(i18n.language, {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
  return (
    <FanOutPage
      title={t('title')}
      description={t('description')}
      apps={apps}
      state={state}
      checking={t('checking', { count: state.pending })}
      failedText={t('failedReads', { count: state.failed })}
      retryText={t('retry')}
      empty={submissions.length === 0}
      emptyIcon={<InboxGlassIcon className="size-6" />}
      emptyTitle={t(denied ? 'deniedTitle' : 'emptyTitle')}
      emptyDescription={t(denied ? 'deniedDescription' : 'emptyDescription')}
    >
      <ul className="space-y-2">
        {submissions.map((s) => (
          <li
            key={`${s.app}/${s.form}/${s.id}`}
            className="space-y-2 rounded-md border border-border px-3 py-2"
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <TruncatedText
                as={Link}
                text={`${s.app} / ${s.form}`}
                className="font-medium hover:underline"
                tagProps={{ to: '/apps/$name/forms', params: { name: s.app } }}
              />
              <time
                dateTime={s.created_at}
                className="text-xs text-muted-foreground"
              >
                {time.format(new Date(s.created_at))}
              </time>
            </div>
            <dl className="grid gap-x-3 gap-y-1 text-sm sm:grid-cols-[max-content_1fr]">
              {Object.entries(s.fields).map(([key, value]) => (
                <div key={key} className="contents">
                  <dt className="text-muted-foreground">{key}</dt>
                  <dd className="break-words whitespace-pre-wrap">{value}</dd>
                </div>
              ))}
            </dl>
          </li>
        ))}
      </ul>
    </FanOutPage>
  )
}

// ref: 6074f1fad3da
