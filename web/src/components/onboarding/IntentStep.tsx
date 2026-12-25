import { useTranslation } from 'react-i18next'
import {
  ActivityGlassIcon,
  BoxesGlassIcon,
  CompassGlassIcon,
  GitBranchGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  ServerGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { LiftCheck } from '@/components/ui/lift-check'
import { cn } from '@/lib/utils'
import { INTENTS, type OnboardingIntent } from '../../lib/onboardingRun'
import type { BrandIconName } from '../BrandIcon'
import { BrandTile } from '../BrandLogoBadge'
import { TemplateLogoTile } from '../TemplateLogoTile'
import { useOnboardingFlow } from './onboardingContext'
import { INTENT_PATHS } from './onboardingSteps'
import { rise } from './rise'
import { STEP_ICONS } from './stepIcons'

const ICONS: Record<OnboardingIntent, UiIcon> = {
  code: GitBranchGlassIcon,
  ready: LayersGlassIcon,
  hosted: ServerGlassIcon,
  look: CompassGlassIcon,
}

const BRANDS: Record<'code' | 'hosted', readonly BrandIconName[]> = {
  code: ['github', 'gitlab', 'bitbucket', 'gitea'],
  hosted: ['docker', 'coolify', 'portainer', 'caprover'],
}
const TEMPLATES = [
  { id: 'wordpress', name: 'WordPress' },
  { id: 'immich', name: 'Immich' },
  { id: 'jellyfin', name: 'Jellyfin' },
  { id: 'n8n', name: 'n8n' },
] as const
const LOOK_ICONS = [BoxesGlassIcon, GlobeGlassIcon, ActivityGlassIcon] as const

function Marks({ intent }: { intent: OnboardingIntent }) {
  if (intent === 'ready')
    return TEMPLATES.map(({ id, name }) => (
      <TemplateLogoTile key={id} id={id} name={name} />
    ))
  if (intent === 'look')
    return LOOK_ICONS.map((Icon, i) => (
      <span
        key={i}
        className="flex size-8 items-center justify-center rounded-md bg-foreground/6"
      >
        <Icon className="size-5" />
      </span>
    ))
  return BRANDS[intent].map((name) => (
    <BrandTile key={name} name={name} label={name} size="sm" />
  ))
}

/** PathAhead shows the steps the picked answer leads through. */
function PathAhead({ intent }: { intent: OnboardingIntent }) {
  const { t } = useTranslation('onboarding')
  // The optional steps are one entry here, or the row would read as homework.
  const steps = INTENT_PATHS[intent].filter(
    (id) => !['intent', 'live', 'extras', 'finish'].includes(id),
  )
  return (
    <section aria-label={t('intent.path')} className="space-y-2">
      <h3 className="text-sm font-medium text-muted-foreground">
        {t('intent.path')}
      </h3>
      <ol key={intent} className="flex flex-wrap items-center gap-2">
        {steps.map((id, i) => {
          const Icon = STEP_ICONS[id]
          return (
            <li
              key={id}
              className={cn(
                'flex items-center gap-1.5 rounded-full bg-foreground/6 py-1.5 pr-3 pl-2 text-sm font-medium',
                rise(i),
              )}
            >
              <Icon aria-hidden="true" className="size-4.5 text-brand" />
              {t(`steps.${id}.label`)}
            </li>
          )
        })}
        <li className="text-sm text-muted-foreground">
          {t('intent.optional')}
        </li>
      </ol>
    </section>
  )
}

/** IntentStep asks the one question that shapes the rest: the recommended answer comes first and is preselected. */
export function IntentStep() {
  const { t } = useTranslation('onboarding')
  const { intent, recommended, update } = useOnboardingFlow()
  const order = [recommended, ...INTENTS.filter((i) => i !== recommended)]
  return (
    <div className="space-y-5">
      <fieldset className="border-0 p-0">
        <legend className="sr-only">{t('steps.intent.title')}</legend>
        <div className="grid gap-3 sm:grid-cols-2">
          {order.map((id) => {
            const Icon = ICONS[id]
            const selected = id === intent
            return (
              <label
                key={id}
                data-selected={selected}
                className="glinr-lift flex min-h-36 cursor-pointer flex-col gap-1.5 p-4 has-focus-visible:ring-3 has-focus-visible:ring-ring/50"
              >
                <input
                  type="radio"
                  name="onboarding-intent"
                  className="sr-only"
                  checked={selected}
                  onChange={() => update({ intent: id })}
                />
                {selected ? <LiftCheck /> : null}
                <span className="flex items-center gap-2.5 pr-6">
                  <Icon aria-hidden="true" className="size-7 text-brand" />
                  <span className="text-lg font-semibold">
                    {t(`intent.${id}.title`)}
                  </span>
                  {id === recommended ? (
                    <Badge variant="accent">{t('intent.recommended')}</Badge>
                  ) : null}
                </span>
                <span className="text-sm text-muted-foreground">
                  {t(`intent.${id}.hint`)}
                </span>
                <span aria-hidden="true" className="mt-auto flex gap-2 pt-2">
                  <Marks intent={id} />
                </span>
              </label>
            )
          })}
        </div>
      </fieldset>
      <PathAhead intent={intent} />
    </div>
  )
}

// ref: 7ba85028c9c0
