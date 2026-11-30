import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { cn } from '@/lib/utils'
import {
  recommendRoute,
  type Answer,
  type GuideRoute,
} from '../../lib/clusterGuide'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { AGENT_SETTING, SETTINGS_HREF } from './AgentConnectForm'

const ROUTES: readonly GuideRoute[] = [
  'reachable',
  'local',
  'firewalled',
  'cloud',
]

export function ConnectGuide({
  onUseForm,
  onUseEks,
  onUseGke,
  onUseAks,
  onUseAgent,
}: Readonly<{
  onUseForm: (local: boolean) => void
  onUseEks: () => void
  onUseGke: () => void
  onUseAks: () => void
  onUseAgent: () => void
}>) {
  const { t } = useTranslation('clusters')
  const settings = useRuntimeSettings()
  const [reachable, setReachable] = useState<Answer>('unsure')
  const [local, setLocal] = useState<Answer>('unsure')
  const [picked, setPicked] = useState<GuideRoute | null>(null)

  const flag = (key: string) =>
    settings.data?.settings.find((s) => s.key === key)?.value === true
  const eksOn = flag('k8s.eks_enabled')
  const gkeOn = flag('k8s.gke_enabled')
  const aksOn = flag('k8s.aks_enabled')
  const localOn = flag('k8s.local_clusters_enabled')
  const agentOn = flag(AGENT_SETTING)
  const suggested = recommendRoute(reachable, local)

  const answers = [
    {
      id: 'reachable' as const,
      label: t('guide.questions.reachable'),
      value: reachable,
      set: setReachable,
    },
    {
      id: 'local' as const,
      label: t('guide.questions.local'),
      value: local,
      set: setLocal,
    },
  ]
  const options = [
    { value: 'yes' as const, label: t('guide.questions.yes') },
    { value: 'no' as const, label: t('guide.questions.no') },
    { value: 'unsure' as const, label: t('guide.questions.unsure') },
  ]

  function badge(route: GuideRoute) {
    if (route === 'firewalled') return t('guide.experimental')
    if (route === 'cloud')
      return eksOn || gkeOn || aksOn ? t('guide.available') : null
    return null
  }

  return (
    <section
      aria-label={t('guide.title')}
      className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3"
    >
      <div className="flex flex-col gap-0.5">
        <h2 className="text-sm font-semibold">{t('guide.title')}</h2>
        <p className="text-xs text-muted-foreground">{t('guide.intro')}</p>
      </div>

      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        {answers.map((q) => (
          <div key={q.id} className="flex flex-wrap items-center gap-2">
            <span className="text-xs">{q.label}</span>
            <SegmentedControl<Answer>
              aria-label={q.label}
              value={q.value}
              onValueChange={q.set}
              options={options}
            />
          </div>
        ))}
      </div>
      {suggested ? (
        <p role="status" className="text-sm">
          <span className="font-medium">{t('guide.suggestion.label')}</span>
          {': '}
          {t(`guide.suggestion.${suggested}`)}
        </p>
      ) : null}

      <ul className="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
        {ROUTES.map((route) => {
          const label = badge(route)
          const active = picked === route
          return (
            <li key={route}>
              <button
                type="button"
                aria-pressed={active}
                onClick={() => {
                  setPicked(route)
                }}
                className={cn(
                  'flex h-full w-full flex-col items-start gap-1 rounded-md border bg-background p-3 text-left text-sm transition-colors motion-reduce:transition-none hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring',
                  active || suggested === route
                    ? 'border-primary'
                    : 'border-border',
                )}
              >
                <span className="flex w-full items-start justify-between gap-2">
                  <span className="font-medium">
                    {t(`guide.${route}.title`)}
                  </span>
                  {suggested === route ? (
                    <span className="shrink-0 rounded bg-primary px-1.5 py-0.5 text-xs font-medium text-primary-foreground">
                      {t('guide.recommended')}
                    </span>
                  ) : label ? (
                    <span className="shrink-0 rounded bg-muted px-1.5 py-0.5 text-xs font-medium text-muted-foreground">
                      {label}
                    </span>
                  ) : null}
                </span>
                <span className="text-xs text-muted-foreground">
                  {t(`guide.${route}.description`)}
                </span>
                <span className="text-xs">
                  <span className="font-medium">{t('guide.needs')}: </span>
                  {t(`guide.${route}.needs`)}
                </span>
              </button>
            </li>
          )
        })}
      </ul>

      {picked === 'reachable' || picked === 'local' ? (
        <div className="flex flex-col gap-1">
          {picked === 'local' && settings.data && !localOn ? (
            <p className="text-xs text-muted-foreground">
              {t('guide.localOffNote')}{' '}
              <a
                href="/settings/security-runtime"
                className="underline underline-offset-2"
              >
                {t('guide.cloud.settingsLink')}
              </a>
            </p>
          ) : null}
          <div>
            <Button
              type="button"
              size="sm"
              onClick={() => {
                onUseForm(picked === 'local')
              }}
            >
              {t('guide.useForm')}
            </Button>
          </div>
        </div>
      ) : null}

      {picked === 'cloud' ? (
        <div className="flex flex-col gap-2 text-xs">
          <ul className="flex flex-wrap gap-2">
            <li className="rounded bg-muted px-1.5 py-0.5">
              {t('guide.cloud.eks')}
              {': '}
              {eksOn ? t('guide.available') : t('guide.turnOnInSettings')}
            </li>
            <li className="rounded bg-muted px-1.5 py-0.5">
              {t('guide.cloud.gke')}
              {': '}
              {gkeOn ? t('guide.available') : t('guide.turnOnInSettings')}
            </li>
            <li className="rounded bg-muted px-1.5 py-0.5">
              {t('guide.cloud.aks')}
              {': '}
              {aksOn ? t('guide.available') : t('guide.turnOnInSettings')}
            </li>
          </ul>
          {eksOn ? (
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-muted-foreground">
                {t('guide.cloud.eksOnHint')}
              </span>
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  onUseEks()
                }}
              >
                {t('guide.cloud.useEks')}
              </Button>
            </div>
          ) : (
            <p className="text-muted-foreground">
              {t('guide.cloud.eksOffHint')}{' '}
              <a
                href="/settings/security-runtime"
                className="underline underline-offset-2"
              >
                {t('guide.cloud.settingsLink')}
              </a>
            </p>
          )}
          {gkeOn ? (
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-muted-foreground">
                {t('guide.cloud.gkeOnHint')}
              </span>
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  onUseGke()
                }}
              >
                {t('guide.cloud.useGke')}
              </Button>
            </div>
          ) : (
            <p className="text-muted-foreground">
              {t('guide.cloud.gkeOffHint')}{' '}
              <a
                href="/settings/security-runtime"
                className="underline underline-offset-2"
              >
                {t('guide.cloud.settingsLink')}
              </a>
            </p>
          )}
          {aksOn ? (
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-muted-foreground">
                {t('guide.cloud.aksOnHint')}
              </span>
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  onUseAks()
                }}
              >
                {t('guide.cloud.useAks')}
              </Button>
            </div>
          ) : (
            <p className="text-muted-foreground">
              {t('guide.cloud.aksOffHint')}{' '}
              <a
                href="/settings/security-runtime"
                className="underline underline-offset-2"
              >
                {t('guide.cloud.settingsLink')}
              </a>
            </p>
          )}
        </div>
      ) : null}

      {picked === 'firewalled' ? (
        <div className="flex flex-col gap-2 text-xs">
          <p className="text-muted-foreground">
            {t('guide.firewalled.imageNote')}
          </p>
          {agentOn ? (
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-muted-foreground">
                {t('guide.firewalled.onHint')}
              </span>
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  onUseAgent()
                }}
              >
                {t('guide.firewalled.useAgent')}
              </Button>
            </div>
          ) : (
            <p className="text-muted-foreground">
              {t('guide.turnOnInSettings')}
              {': '}
              {t('guide.firewalled.offHint')}{' '}
              <a href={SETTINGS_HREF} className="underline underline-offset-2">
                {t('guide.cloud.settingsLink')}
              </a>
            </p>
          )}
        </div>
      ) : null}
    </section>
  )
}
