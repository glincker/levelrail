import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon, CircleCheckGlassIcon } from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { AppLive } from './AppLive'
import { useOnboardingFlow } from './onboardingContext'
import { groupSteps } from './onboardingSteps'
import { rise } from './rise'
import { ServerAttentionPanel } from './ServerAttentionPanel'
import { STEP_ICONS } from './stepIcons'
import { useExtraSteps } from './useExtraSteps'
import { useServerAttention } from './useServerAttention'
import { useStepDone } from './useStepDone'

/** FinishStep shows the first app at its address, then what was set up and what was skipped; each entry reopens its step. */
export function FinishStep() {
  const { t } = useTranslation('onboarding')
  const { run, intent, update, goTo } = useOnboardingFlow()
  // Only admins reach this step.
  const done = useStepDone(true, true)
  const optional = useExtraSteps()
  const attention = useServerAttention(true)
  return (
    <div className="space-y-3">
      <ServerAttentionPanel attention={attention} />
      {run.app ? (
        <AppLive name={run.app.name} since={run.app.at} qr />
      ) : (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-brand/8 p-4">
          <p className="min-w-0 flex-1 basis-60 text-base">
            {t('finish.noApp')}
          </p>
          <Button
            type="button"
            onClick={() => {
              // The other paths have no deploy step to go to.
              if (intent !== 'code' && intent !== 'ready')
                update({ intent: 'ready' })
              goTo('app')
            }}
          >
            {t('first.title')}
            <ArrowRightGlassIcon aria-hidden="true" />
          </Button>
        </div>
      )}
      <section aria-label={t('finish.summary')} className="space-y-2">
        <div className="flex flex-wrap items-baseline justify-between gap-x-4">
          <h3 className="text-base font-semibold">{t('finish.summary')}</h3>
          <p className="mr-auto text-sm text-muted-foreground tabular-nums">
            {t('finish.summaryCount', {
              n: optional.filter((s) => done.has(s)).length,
              total: optional.length,
            })}
          </p>
          <Link
            to="/get-started"
            className={buttonVariants({
              size: 'sm',
              variant: 'link',
              className: 'px-0',
            })}
          >
            {t('finish.guide')}
          </Link>
        </div>
        <div className="grid gap-3 sm:grid-cols-3">
          {groupSteps(optional).map(({ group, steps }, i) => (
            <div
              key={group}
              className={cn('rounded-2xl bg-foreground/4 p-3', rise(i))}
            >
              <h4 className="px-2 pb-1 text-sm font-medium text-muted-foreground">
                {t(`rail.groups.${group}`)}
              </h4>
              <ul>
                {steps.map((id) => {
                  const Icon = STEP_ICONS[id]
                  return (
                    <li key={id}>
                      <button
                        type="button"
                        onClick={() => goTo(id)}
                        className="flex w-full items-center gap-2.5 rounded-lg px-2 py-1 text-left outline-none hover:bg-foreground/6 focus-visible:ring-3 focus-visible:ring-ring/50"
                      >
                        <Icon
                          aria-hidden="true"
                          className="size-5 shrink-0 text-brand"
                        />
                        <span className="min-w-0 flex-1 text-sm">
                          {t(`steps.${id}.label`)}
                        </span>
                        {done.has(id) ? (
                          <CircleCheckGlassIcon
                            role="img"
                            aria-label={t('finish.set')}
                            className="size-5 shrink-0 text-tone-success"
                          />
                        ) : (
                          <span className="text-sm font-medium text-brand">
                            {t('finish.add')}
                          </span>
                        )}
                      </button>
                    </li>
                  )
                })}
              </ul>
            </div>
          ))}
        </div>
      </section>
    </div>
  )
}
