import { useEffect, useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowLeftGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { readRun, writeRun } from '../../lib/onboardingRun'
import { ONBOARDING_PATH, leaveOnboarding } from '../../lib/onboardingTakeover'
import {
  connectionCount,
  gitProvidersQueryOptions,
} from '../../queries/gitProviders'
import { useSetOnboarding } from '../../queries/meOnboarding'

const CONFIRM_PARAM = 'github_app'

// GitHub can come back with a choice still to make on this page.
const waitsForConfirm = () =>
  new URLSearchParams(window.location.search).get(CONFIRM_PARAM) === 'confirm'

/** OnboardingReturn brings the user back to setup: by itself once a git account is connected, else with one button. */
export default function OnboardingReturn() {
  const { t } = useTranslation('onboarding')
  const navigate = useNavigate()
  const [away, setAway] = useState(() => readRun().away)
  const providers = useQuery({
    ...gitProvidersQueryOptions(),
    enabled: away !== undefined,
  })
  const { mutate: save } = useSetOnboarding()

  const connected =
    away !== undefined &&
    connectionCount(providers.data) > away.providers &&
    !waitsForConfirm()
  // The target is a constant, so nothing in the address decides where this goes.
  const back = () => void navigate({ to: ONBOARDING_PATH })
  useEffect(() => {
    if (connected) void navigate({ to: ONBOARDING_PATH })
  }, [connected, navigate])

  if (!away || connected) return null
  return (
    <div
      role="region"
      aria-label={t('return.label')}
      className="fixed inset-x-0 bottom-20 z-40 mx-auto flex w-fit max-w-[calc(100vw-2rem)] items-center gap-3 rounded-2xl bg-card py-2 pr-2 pl-4 shadow-(--glinr-elev-3) md:bottom-6"
    >
      <p className="text-sm">{t('return.body')}</p>
      <Button type="button" size="sm" onClick={back}>
        <ArrowLeftGlassIcon aria-hidden="true" />
        {t('return.back')}
      </Button>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t('footer.skip')}
        title={t('footer.skip')}
        onClick={() => {
          const { intent, app } = readRun()
          writeRun({ intent, app })
          leaveOnboarding()
          setAway(undefined)
          save({ state: 'snoozed' })
        }}
      >
        <XGlassIcon aria-hidden="true" />
      </Button>
    </div>
  )
}

// ref: 38809842bde5
