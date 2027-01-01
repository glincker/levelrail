import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
  ExternalLinkGlassIcon,
  GlobeGlassIcon,
  LoaderCircleGlassIcon,
  RocketGlassIcon,
  ServerGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { CARD_SURFACE } from '@/components/ui/card'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { PageHero } from '@/components/ui/page-hero'
import { cn } from '@/lib/utils'
import type {
  FirstRunModel,
  FirstRunStep,
  FirstRunStepState,
} from '../../lib/firstRunSteps'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { SpinIcon } from '@/components/ui/levelrail-loader'

const LINK =
  'inline-flex items-center gap-1 pointer-coarse:min-h-10 text-xs font-medium text-foreground underline-offset-2 hover:underline'

function StateIcon({ state }: { state: FirstRunStepState }) {
  const base = 'size-5 shrink-0'
  if (state === 'done') {
    return (
      <CircleCheckGlassIcon
        aria-hidden
        className={cn(base, 'text-tone-success')}
      />
    )
  }
  if (state === 'working') {
    return (
      <SpinIcon
        icon={LoaderCircleGlassIcon}
        aria-hidden
        className={cn(base, 'text-primary lr-spin')}
      />
    )
  }
  if (state === 'failed') {
    return (
      <CircleAlertGlassIcon
        aria-hidden
        className={cn(base, 'text-destructive')}
      />
    )
  }
  if (state === 'attention') {
    return (
      <TriangleAlertGlassIcon
        aria-hidden
        className={cn(base, 'text-tone-warning')}
      />
    )
  }
  return (
    <CircleDashedGlassIcon
      aria-hidden
      className={cn(base, 'text-muted-foreground')}
    />
  )
}

const STEP_ICON = {
  server: ServerGlassIcon,
  domain: GlobeGlassIcon,
  deploy: RocketGlassIcon,
}

const STEP_TONE: Record<FirstRunStepState, GlassTileTone> = {
  done: 'success',
  working: 'accent',
  failed: 'danger',
  attention: 'warning',
  todo: 'muted',
}

function StepItem({
  index,
  step,
  active,
  children,
}: {
  index: number
  step: FirstRunStep
  /** The step needing the user now shows its whole description. */
  active: boolean
  children?: ReactNode
}) {
  const { t } = useTranslation('getStarted')
  const Icon = STEP_ICON[step.id]
  return (
    <li
      data-step={step.id}
      data-state={step.state}
      className="flex min-w-0 flex-1 items-start gap-3"
    >
      <GlassTile tone={STEP_TONE[step.state]}>
        <Icon />
      </GlassTile>
      <div className="min-w-0 flex-1 space-y-0.5">
        <p className="flex items-center gap-1.5 text-sm font-medium text-foreground">
          {index}. {t(`strip.steps.${step.id}.title`)}
          {step.state === 'todo' ? null : <StateIcon state={step.state} />}
        </p>
        <p
          className={cn(
            'text-xs wrap-anywhere text-muted-foreground',
            !active && 'line-clamp-2',
          )}
        >
          {step.detail || t(`strip.steps.${step.id}.${step.state}`)}
        </p>
        {children}
      </div>
    </li>
  )
}

/** FirstRunStrip is the one install-to-live path: three steps until an app runs, then one line with its link. */
export function FirstRunStrip({
  model,
  onDeploy,
  deploying,
  error,
  onContinue,
}: {
  model: FirstRunModel
  onDeploy: () => void
  deploying: boolean
  error?: string
  onContinue?: () => void
}) {
  const { t } = useTranslation('getStarted')

  if (model.live) {
    return (
      <section
        aria-label={t('strip.title')}
        className={cn(
          CARD_SURFACE,
          'flex flex-wrap items-center gap-x-3 gap-y-2 p-3',
        )}
      >
        <CircleCheckGlassIcon
          aria-hidden
          className="size-5 text-tone-success"
        />
        <p className="text-sm font-medium text-foreground">{t('strip.live')}</p>
        {model.address ? (
          <a
            data-primary
            href={model.address}
            target="_blank"
            rel="noreferrer"
            className={buttonVariants({ size: 'sm' })}
          >
            {t('strip.open')}
            <ExternalLinkGlassIcon aria-hidden className="size-4.5" />
            <span className="sr-only">{model.address}</span>
          </a>
        ) : null}
        {model.address ? (
          <TruncatedText
            as="span"
            text={model.address}
            className="min-w-0 truncate text-xs text-muted-foreground"
          />
        ) : null}
        {model.hasDomain || !model.appName ? null : (
          <Link
            to="/apps/$name/domains"
            params={{ name: model.appName }}
            className={cn(LINK, 'ml-auto')}
          >
            {t('strip.addDomain')}
          </Link>
        )}
        {onContinue ? (
          <Button size="sm" variant="ghost" onClick={onContinue}>
            {t('strip.continue')}
          </Button>
        ) : null}
      </section>
    )
  }

  const deployBusy = deploying || model.steps[2]?.state === 'working'
  const primaryLabel =
    model.primary === 'server'
      ? t('strip.review')
      : deploying
        ? t('strip.deploying')
        : t('strip.deploy')

  return (
    <section aria-label={t('strip.title')}>
      <PageHero bands>
        <div className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-base font-semibold text-foreground">
              {t('strip.title')}
            </h2>
            {model.primary === 'server' ? (
              <Link
                data-primary
                to="/settings/system-status"
                className={buttonVariants({ size: 'sm' })}
              >
                {primaryLabel}
              </Link>
            ) : (
              <Button
                data-primary
                size="sm"
                onClick={onDeploy}
                disabled={deployBusy}
              >
                {primaryLabel}
              </Button>
            )}
          </div>
          <ol className="flex flex-col gap-4 md:flex-row">
            {model.steps.map((step, i) => (
              <StepItem
                key={step.id}
                index={i + 1}
                step={step}
                active={
                  step.id === model.primary ||
                  (step.state !== 'done' && step.state !== 'todo')
                }
              >
                {step.id === 'server' &&
                step.state !== 'done' &&
                step.state !== 'todo' ? (
                  <Link to="/settings/system-status" className={LINK}>
                    {t('strip.review')}
                    <ArrowRightGlassIcon aria-hidden className="size-4" />
                  </Link>
                ) : null}
                {step.id === 'deploy' && step.state === 'todo' ? (
                  <Link to="/apps/new" className={LINK}>
                    {t('strip.gitUrl')}
                    <ArrowRightGlassIcon aria-hidden className="size-4" />
                  </Link>
                ) : null}
                {step.id === 'deploy' &&
                step.state === 'failed' &&
                model.appName ? (
                  <Link
                    to="/apps/$name"
                    params={{ name: model.appName }}
                    className={LINK}
                  >
                    {t('strip.viewApp')}
                    <ArrowRightGlassIcon aria-hidden className="size-4" />
                  </Link>
                ) : null}
              </StepItem>
            ))}
          </ol>
          {error ? (
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
          ) : null}
        </div>
      </PageHero>
    </section>
  )
}
