import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  CircleCheckGlassIcon,
  GlobeGlassIcon,
} from '@thesvg/ui-react'
import type { OnboardingIntent } from '../../lib/onboardingRun'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import { BrandIcon, type BrandIconName } from '../BrandIcon'
import { TemplateLogo } from '../TemplateLogo'
import { useOnboardingFlow } from './onboardingContext'
import type { OnboardingStepId } from './onboardingSteps'
import { ThemedArt } from './ThemedArt'
import { useRunApp } from './useRunApp'

const SOURCES: Partial<Record<OnboardingIntent, readonly BrandIconName[]>> = {
  code: ['github', 'gitlab', 'bitbucket'],
  hosted: ['docker', 'coolify', 'portainer'],
}
const READY = ['wordpress', 'immich', 'jellyfin'] as const
const SOURCE_STEPS: readonly OnboardingStepId[] = ['intent', 'app', 'bring']

function Chip({ children }: { children: ReactNode }) {
  return (
    <span className="onboarding-chip flex max-w-full items-center gap-2 rounded-full px-4 py-2 text-sm font-medium">
      {children}
    </span>
  )
}

/** The marks of the picked path, or only the one that was chosen. */
function Marks() {
  const { intent, draft } = useOnboardingFlow()
  if (draft.template)
    return (
      <TemplateLogo id={draft.template} className="size-9" fallback={null} />
    )
  if (intent === 'ready')
    return READY.map((id) => (
      <TemplateLogo key={id} id={id} className="size-9" fallback={null} />
    ))
  const names = draft.source ? [draft.source] : (SOURCES[intent] ?? [])
  return names.map((name) => (
    <BrandIcon key={name} name={name} className="size-9" />
  ))
}

/** StageStory makes the picture follow the person: what they pick and type, and a piece for each part that is in place. */
export function StageStory({
  step,
  passedServer,
}: {
  step: OnboardingStepId
  passedServer: boolean
}) {
  const { t } = useTranslation('onboarding')
  const { run, draft, intent } = useOnboardingFlow()
  const settings = useQuery({ ...ingressSettingsQueryOptions(), retry: false })
  const { live } = useRunApp(run.app?.name)
  const saved = settings.data?.apps_base_domain
  const domain = (step === 'address' ? draft.domain : undefined) || saved
  const appName = run.app?.name ?? (step === 'app' ? draft.app : undefined)
  const pieces = [
    ...(passedServer ? ['server'] : []),
    ...(saved ? ['address'] : []),
    ...(live ? ['app'] : []),
  ]
  return (
    <>
      <div className="absolute inset-x-4 top-5 hidden flex-col items-center gap-3 md:flex">
        {SOURCE_STEPS.includes(step) ? (
          <div
            key={`${intent}-${draft.source ?? draft.template ?? ''}`}
            className="onboarding-marks flex h-9 gap-5"
          >
            <Marks />
          </div>
        ) : null}
        {step === 'finish' && live && run.app ? (
          <Chip>
            <CircleCheckGlassIcon className="size-5 shrink-0 text-tone-success" />
            <span className="wrap-anywhere">
              {t('story.live', { name: run.app.name })}
            </span>
          </Chip>
        ) : null}
        {domain && (step === 'address' || appName) ? (
          <Chip>
            <GlobeGlassIcon className="size-5 shrink-0 text-brand" />
            <span className="font-mono wrap-anywhere">
              {appName ?? 'app'}.{domain}
            </span>
          </Chip>
        ) : appName && !live ? (
          <Chip>
            <BoxGlassIcon className="size-5 shrink-0 text-brand" />
            <span className="wrap-anywhere">{appName}</span>
          </Chip>
        ) : null}
      </div>
      <div className="absolute inset-x-4 bottom-4 hidden justify-center gap-4 md:flex">
        {pieces.map((name) => (
          <span key={name} className="onboarding-piece relative h-20 w-16">
            <ThemedArt
              name={name}
              width={1248}
              height={1560}
              className="object-contain"
            >
              {null}
            </ThemedArt>
            <CircleCheckGlassIcon className="absolute right-0 bottom-1 size-5 text-tone-success" />
          </span>
        ))}
      </div>
    </>
  )
}

// ref: e922770da5ba
