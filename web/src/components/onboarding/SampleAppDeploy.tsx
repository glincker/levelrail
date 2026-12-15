import { useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { RocketGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { appListQueryOptions } from '../../queries/apps'
import { useDeployServiceTemplateNow } from '../../queries/serviceTemplates'
import {
  APP_POLL_INTERVAL_MS,
  APP_SLOW_AFTER_MS,
  SAMPLE_TEMPLATE_ID,
  firstAppPhase,
} from '../../lib/firstApp'
import { setVisibleInterval } from '../../lib/pageVisibility'
import { PresetCards } from '../schedule/PresetCards'
import { FirstAppStatus } from '../getStarted/FirstAppStatus'

const CLOCK_TICK_MS = 5_000

function SampleProgress({ name, since }: { name: string; since: number }) {
  const apps = useQuery({
    ...appListQueryOptions(),
    refetchInterval: (q) => {
      const app = (q.state.data ?? []).find((a) => a.name === name)
      return app?.status.variant === 'success' ? false : APP_POLL_INTERVAL_MS
    },
  })
  const [now, setNow] = useState(since)
  // A clock tick lets a stuck deploy turn "slow" without waiting for new data.
  useEffect(() => {
    const stop = setVisibleInterval(() => setNow(Date.now()), CLOCK_TICK_MS)
    return () => stop()
  }, [])
  const app = (apps.data ?? []).find((a) => a.name === name)
  if (!app) return null
  const phase = firstAppPhase(app, since, now, APP_SLOW_AFTER_MS)
  return <FirstAppStatus app={app} phase={phase} />
}

/** SampleAppDeploy leads onboarding with one preselected action: a small catalog template deployed in one click. */
export function SampleAppDeploy() {
  const t = useUntypedNamespaceT('onboarding')
  const deployNow = useDeployServiceTemplateNow()
  const [started, setStarted] = useState<{ name: string; at: number } | null>(
    null,
  )

  const deploy = () => {
    deployNow.mutate(SAMPLE_TEMPLATE_ID, {
      onSuccess: (result) => {
        setStarted({
          name: result.services[0]?.name ?? result.app_id,
          at: Date.now(),
        })
      },
      onError: (err) => {
        toast.add({
          title: t('sample.error', { message: err.message }),
          type: 'error',
        })
      },
    })
  }

  return (
    <section aria-label={t('sample.label')} className="space-y-2">
      <PresetCards
        ariaLabel={t('sample.label')}
        className="grid-cols-1 sm:grid-cols-1 lg:grid-cols-1"
        value={SAMPLE_TEMPLATE_ID}
        onChange={() => undefined}
        cards={[
          {
            id: SAMPLE_TEMPLATE_ID,
            label: `${t('sample.title')} (${t('sample.recommended')})`,
            caption: t('sample.caption'),
            icon: <RocketGlassIcon aria-hidden="true" className="size-5" />,
          },
        ]}
      />
      {started ? (
        <SampleProgress name={started.name} since={started.at} />
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" disabled={deployNow.isPending} onClick={deploy}>
            {deployNow.isPending ? t('sample.deploying') : t('sample.deploy')}
          </Button>
          <span className="text-xs text-muted-foreground">
            {t('sample.otherLabel')}
          </span>
          <Link
            to="/apps/new"
            className={buttonVariants({ size: 'sm', variant: 'ghost' })}
          >
            {t('sample.other')}
          </Link>
        </div>
      )}
    </section>
  )
}

// ref: ec435c4db18b
