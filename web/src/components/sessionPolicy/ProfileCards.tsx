import { useId, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CoffeeGlassIcon,
  LockGlassIcon,
  ScaleGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { GlassTile, type GlassTileTone } from '@/components/ui/glass-tile'
import { optionCardClass } from '@/components/ui/option-card'
import { cn } from '@/lib/utils'
import { PROFILE_IDS, type ProfileId } from './policyModel'

const LOOK: Record<ProfileId, { icon: ReactNode; tone: GlassTileTone }> = {
  relaxed: { icon: <CoffeeGlassIcon />, tone: 'warning' },
  balanced: { icon: <ScaleGlassIcon />, tone: 'accent' },
  strict: { icon: <LockGlassIcon />, tone: 'success' },
}

/** Three ready answers that fill every field below, so nobody starts from an empty form. */
export function ProfileCards({
  value,
  onSelect,
  results,
  legend,
}: {
  value: ProfileId | null
  onSelect: (id: ProfileId) => void
  /** One plain line per profile: what people will notice. */
  results: Record<ProfileId, string>
  legend?: string
}) {
  const { t } = useTranslation('sso')
  const name = useId()
  return (
    <fieldset className="@container/profiles">
      <legend className="mb-2 text-sm font-medium">
        {legend ?? t('policy.form.start')}
      </legend>
      <div className="grid gap-2 @xl/profiles:grid-cols-3">
        {PROFILE_IDS.map((id) => (
          <label
            key={id}
            className={cn(
              optionCardClass(value === id),
              'flex cursor-pointer items-start gap-3 p-3 has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-state-accent',
              value !== id && 'ring-transparent',
            )}
          >
            <input
              type="radio"
              className="sr-only"
              name={name}
              checked={value === id}
              onChange={() => onSelect(id)}
            />
            <GlassTile size="sm" tone={LOOK[id].tone}>
              {LOOK[id].icon}
            </GlassTile>
            <span className="min-w-0 space-y-0.5">
              <span className="flex flex-wrap items-center gap-1.5 text-sm font-medium">
                {t(`policy.profile.${id}`)}
                {id === 'balanced' ? (
                  <Badge variant="success">
                    {t('policy.profile.recommended')}
                  </Badge>
                ) : null}
              </span>
              <span className="block text-xs text-muted-foreground">
                {results[id]}
              </span>
            </span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}
