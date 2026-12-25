import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useJobHealth } from '../../queries/jobHealth'

const JobTuneDialog = lazy(() => import('./JobTuneDialog'))

export default function JobHealthCard({ appName }: { appName: string }) {
  const { t } = useTranslation('jobHealth')
  const { data, error } = useJobHealth(appName)
  const [scope, setScope] = useState<string | null>(null)
  const jobs = data?.jobs ?? []
  if (!error && jobs.length === 0) return null
  const found = jobs.filter((j) => j.finding).length

  return (
    <section className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border p-4">
      <div>
        <h2 className="text-sm font-medium text-foreground">{t('title')}</h2>
        <p className="mt-1 text-xs text-muted-foreground">
          {error ? error.message : t('summary', { count: found })}
        </p>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {found > 0 ? (
          <Button type="button" onClick={() => setScope(appName)}>
            {t('review')}
          </Button>
        ) : null}
        <Button type="button" variant="outline" onClick={() => setScope('')}>
          {t('allApps')}
        </Button>
      </div>
      {scope !== null ? (
        <Suspense fallback={null}>
          <JobTuneDialog app={scope} onClose={() => setScope(null)} />
        </Suspense>
      ) : null}
    </section>
  )
}

// ref: fc63b53948c8
