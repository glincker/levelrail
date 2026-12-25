import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CircleGlassIcon,
  SparklesGlassIcon,
  SquareGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import {
  VISUAL_EFFECTS,
  setVisualEffects,
  useVisualEffects,
  type VisualEffects,
} from '../lib/visualEffects'
import { Button } from './ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from './ui/dropdown-menu'

const ICONS: Record<VisualEffects, UiIcon> = {
  full: SparklesGlassIcon,
  calm: CircleGlassIcon,
  simple: SquareGlassIcon,
}

/** EffectsToggle picks how much the screen around the card does: everything, still pictures, or a plain page. */
export function EffectsToggle() {
  const { t } = useTranslation('uiShared')
  const effects = useVisualEffects()
  const Current = ICONS[effects]
  const label = t('effects.label', { name: t(`effects.${effects}.name`) })
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            className="max-sm:size-10"
            aria-label={label}
            title={label}
          />
        }
      >
        <Current />
      </DropdownMenuTrigger>
      <DropdownMenuContent aria-label={t('effects.menu')} className="min-w-64">
        {VISUAL_EFFECTS.map((value) => {
          const Icon = ICONS[value]
          return (
            <DropdownMenuItem
              key={value}
              onClick={() => setVisualEffects(value)}
            >
              <Icon size="1.4em" />
              <span className="flex flex-1 flex-col">
                {t(`effects.${value}.name`)}
                <span className="text-sm text-muted-foreground">
                  {t(`effects.${value}.hint`)}
                </span>
              </span>
              {value === effects ? (
                <CheckGlassIcon size="1.4em" aria-hidden="true" />
              ) : null}
            </DropdownMenuItem>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// ref: be90bc7f7d65
