import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { FlagGlassIcon } from '@thesvg/ui-react'
import { useFleetFeatureFlags } from '@/queries/featureFlags'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { FanOutPage } from './FanOutPage'

export function FeatureFlagsOverviewPage() {
  const { t } = useTranslation('featureFlagsPage')
  const { apps, flags, state } = useFleetFeatureFlags()
  const [search, setSearch] = useState('')
  const needle = search.trim().toLowerCase()
  const shown = flags.filter((f) => f.key.toLowerCase().includes(needle))
  return (
    <FanOutPage
      title={t('title')}
      description={t('description')}
      apps={apps}
      state={state}
      checking={t('checking', { count: state.pending })}
      failedText={t('failedApps', { count: state.failed })}
      retryText={t('retry')}
      empty={flags.length === 0}
      emptyIcon={<FlagGlassIcon className="size-6" />}
      emptyTitle={t('emptyTitle')}
      emptyDescription={t('emptyDescription')}
    >
      <Input
        type="search"
        className="sm:max-w-xs"
        aria-label={t('search')}
        placeholder={t('search')}
        value={search}
        onChange={(e) => {
          setSearch(e.target.value)
        }}
      />
      {shown.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('noMatch')}</p>
      ) : (
        <ul className="space-y-2">
          {shown.map((f) => (
            <li
              key={f.key}
              className="space-y-2 rounded-md border border-border px-3 py-2"
            >
              <h2 className="font-mono text-sm font-medium">{f.key}</h2>
              <ul className="flex flex-wrap gap-2">
                {f.apps.map(({ app, flag }) => (
                  <li key={app}>
                    <Link
                      to="/apps/$name/feature-flags"
                      params={{ name: app }}
                      className="inline-flex items-center gap-2 rounded-md border border-border px-2 py-1 text-sm hover:bg-muted"
                    >
                      {app}
                      <Badge variant={flag.enabled ? 'default' : 'outline'}>
                        {flag.enabled
                          ? t('on', { percent: flag.rollout_percentage })
                          : t('off')}
                      </Badge>
                    </Link>
                  </li>
                ))}
              </ul>
            </li>
          ))}
        </ul>
      )}
    </FanOutPage>
  )
}

// ref: 7a56dff00bfb
