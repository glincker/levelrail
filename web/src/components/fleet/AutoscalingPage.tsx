import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ScaleGlassIcon } from '@thesvg/ui-react'
import { atMaximum, lastScaleAt, useFleetAutoscale } from '@/queries/autoscale'
import { Badge } from '@/components/ui/badge'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { FanOutPage } from './FanOutPage'

export function AutoscalingPage() {
  const { t, i18n } = useTranslation('autoscalingPage')
  const { apps, policies, state } = useFleetAutoscale()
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
      failedText={t('failedApps', { count: state.failed })}
      retryText={t('retry')}
      empty={policies.length === 0}
      emptyIcon={<ScaleGlassIcon className="size-6" />}
      emptyTitle={t('emptyTitle')}
      emptyDescription={t('emptyDescription')}
    >
      <ul className="space-y-2">
        {policies.map((p) => {
          const last = lastScaleAt(p)
          return (
            <li
              key={p.app}
              className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border px-3 py-2"
            >
              <TruncatedText
                as={Link}
                text={p.app}
                className="font-medium hover:underline"
                tagProps={{
                  to: '/apps/$name/resources',
                  params: { name: p.app },
                }}
              />
              <span className="flex flex-wrap items-center gap-2 text-sm">
                {atMaximum(p) ? (
                  <Badge variant="destructive">{t('atMaximum')}</Badge>
                ) : null}
                <Badge variant="outline">
                  {t('replicas', {
                    current: p.current,
                    min: p.effective_min,
                    max: p.effective_max,
                  })}
                </Badge>
                <span className="text-muted-foreground">
                  {last
                    ? t('lastScale', { time: time.format(new Date(last)) })
                    : t('neverScaled')}
                </span>
              </span>
            </li>
          )
        })}
      </ul>
    </FanOutPage>
  )
}

// ref: e08462ad5b49
