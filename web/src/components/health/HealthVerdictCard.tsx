import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CirclePauseGlassIcon,
  CircleQuestionMarkGlassIcon,
  MoonGlassIcon,
  OctagonAlertGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { formatTime } from '@/lib/formatDate'
import { InfoTip } from '../kit/InfoTip'
import { RelativeTime } from '../kit/RelativeTime'
import { TONE } from '../kit/tone'
import type {
  HealthVerdict,
  VerdictFact,
  VerdictState,
} from '../../lib/healthVerdict'
import { formatRelative } from '../kit/formatRelative'
import { VERDICT_TONE } from './verdictStyle'
import { useMinuteNow } from '../../hooks/useMinuteNow'

const ICON: Record<VerdictState, typeof MoonGlassIcon> = {
  asleep: MoonGlassIcon,
  stopped: CirclePauseGlassIcon,
  unknown: CircleQuestionMarkGlassIcon,
  failing: OctagonAlertGlassIcon,
  degraded: TriangleAlertGlassIcon,
  healthy: CircleCheckGlassIcon,
}

function useFactText() {
  const { t } = useTranslation('settingsKit')
  const now = useMinuteNow()
  return (fact: VerdictFact): string => {
    switch (fact.kind) {
      case 'probe':
        return fact.code
          ? t('healthPage.fact.probeCode', {
              target: fact.target,
              code: fact.code,
            })
          : t('healthPage.fact.probeError', {
              target: fact.target,
              error: fact.error ?? '',
            })
      case 'crashloop':
        return t('healthPage.fact.crashloop')
      case 'restarts':
        return fact.window === 'day'
          ? t('healthPage.fact.restartsDay', { count: fact.count })
          : t('healthPage.fact.restarts', { count: fact.count })
      case 'afterDeploy':
        return t('healthPage.fact.afterDeploy', { id: fact.deployId })
      case 'deployFailed':
        return t('healthPage.fact.deployFailed')
      case 'condition':
        return fact.text
      case 'log':
        return t('healthPage.fact.log', { line: fact.line })
      case 'lastDeploy':
        return t('healthPage.fact.lastDeploy', {
          time: formatRelative(fact.at, now),
        })
      case 'advice':
        return t('healthPage.fact.advice', { count: fact.count })
    }
  }
}

/** One answer: the state, the evidence, since when, and the one next step. */
export function HealthVerdictCard({
  verdict,
  action,
  footer,
}: Readonly<{
  verdict: HealthVerdict
  action?: ReactNode
  footer?: ReactNode
}>) {
  const { t } = useTranslation('settingsKit')
  const factText = useFactText()
  const tone = TONE[VERDICT_TONE[verdict.state]]
  const Icon = ICON[verdict.state]
  const hint =
    verdict.state === 'asleep'
      ? t('healthPage.verdict.asleepHint')
      : verdict.state === 'healthy' && verdict.facts.length === 0
        ? t('healthPage.verdict.healthyHint')
        : null
  return (
    <section
      aria-label={t('healthPage.verdict.label')}
      data-state={verdict.state}
      className={cn(
        'relative overflow-hidden rounded-xl border p-4 pl-5',
        tone.border,
        tone.soft,
      )}
    >
      <span
        aria-hidden="true"
        className={cn('absolute inset-y-0 left-0 w-1.5', tone.solid)}
      />
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <Icon aria-hidden="true" size="2.5rem" className={tone.text} />
        <div className="min-w-0 flex-1 basis-56">
          <p className="flex flex-wrap items-baseline gap-x-3">
            <span
              role="status"
              className={cn('text-2xl font-semibold', tone.text)}
            >
              {t(`healthPage.state.${verdict.label}`)}
            </span>
            {verdict.since ? (
              <span className="text-sm text-foreground">
                {t('healthPage.verdict.since', {
                  time: formatTime(new Date(verdict.since)),
                })}{' '}
                <span className="text-muted-foreground">
                  (<RelativeTime at={verdict.since} live />)
                </span>
              </span>
            ) : verdict.state === 'failing' || verdict.state === 'degraded' ? (
              <span className="text-sm text-muted-foreground">
                {t('healthPage.verdict.sinceUnknown')}
              </span>
            ) : null}
            <InfoTip>{t('healthPage.verdict.tip')}</InfoTip>
          </p>
          {verdict.facts.length > 0 ? (
            <ul className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-sm text-foreground">
              {verdict.facts.map((fact) => (
                <li key={fact.kind} className="min-w-0 break-words">
                  {factText(fact)}
                </li>
              ))}
            </ul>
          ) : null}
          {hint ? <p className="mt-1 text-sm">{hint}</p> : null}
        </div>
        {action ? <div className="shrink-0">{action}</div> : null}
      </div>
      {footer}
    </section>
  )
}

// ref: d744983dc53b
