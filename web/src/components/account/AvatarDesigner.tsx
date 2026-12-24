import { useTranslation } from 'react-i18next'
import { ShuffleGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { GeneratedAvatar } from '../GeneratedAvatar'
import {
  AVATAR_PALETTES,
  AVATAR_PALETTE_NAMES,
  AVATAR_STYLES,
  type AvatarRecipe,
} from '../../lib/generatedAvatar'

const RING =
  'relative block cursor-pointer overflow-hidden rounded-full ring-1 ring-foreground/15 ring-offset-2 ring-offset-popover peer-checked:ring-2 peer-checked:ring-state-accent peer-focus-visible:ring-2 peer-focus-visible:ring-ring'

// Style, color and shuffle. Native radios, so arrow keys work without extra code.
export function AvatarDesigner({
  name,
  recipe,
  onChange,
}: {
  name: string
  recipe: AvatarRecipe
  onChange: (recipe: AvatarRecipe) => void
}) {
  const { t } = useTranslation('settings')
  return (
    <div className="space-y-4">
      <fieldset>
        <legend className="sr-only">{t('avatarPicker.generated')}</legend>
        <div className="grid grid-cols-5 gap-3">
          {AVATAR_STYLES.map((s) => (
            <label key={s} title={t(`avatarPicker.styles.${s}`)}>
              <input
                type="radio"
                name="avatar-art"
                className="peer sr-only"
                aria-label={t(`avatarPicker.styles.${s}`)}
                checked={recipe.style === s}
                onChange={() => onChange({ ...recipe, style: s })}
              />
              <span className={`${RING} aspect-square w-full`}>
                <GeneratedAvatar
                  id={recipe.seed}
                  name={name}
                  variant={s}
                  palette={recipe.palette}
                />
              </span>
            </label>
          ))}
          <Button
            type="button"
            variant="outline"
            aria-label={t('avatarPicker.shuffle')}
            title={t('avatarPicker.shuffle')}
            className="aspect-square h-auto w-full rounded-full p-0"
            onClick={() =>
              onChange({ ...recipe, seed: Math.random().toString(36).slice(2) })
            }
          >
            <ShuffleGlassIcon aria-hidden="true" className="size-6" />
          </Button>
        </div>
      </fieldset>
      <fieldset>
        <legend className="mb-2 text-sm font-medium">
          {t('avatarPicker.color')}
        </legend>
        <div className="flex flex-wrap gap-3">
          {AVATAR_PALETTE_NAMES.map((p) => {
            const [dark, mid, light] = AVATAR_PALETTES[p]
            return (
              <label key={p} title={t(`avatarPicker.colors.${p}`)}>
                <input
                  type="radio"
                  name="avatar-color"
                  className="peer sr-only"
                  aria-label={t(`avatarPicker.colors.${p}`)}
                  checked={recipe.palette === p}
                  onChange={() => onChange({ ...recipe, palette: p })}
                />
                <span className={`${RING} size-7 pointer-coarse:size-9`}>
                  <svg
                    viewBox="0 0 30 30"
                    aria-hidden="true"
                    className="absolute inset-0 size-full -rotate-45"
                  >
                    <rect width="30" height="30" fill={mid} />
                    <rect width="30" height="10" fill={dark} />
                    <rect y="20" width="30" height="10" fill={light} />
                  </svg>
                </span>
              </label>
            )
          })}
        </div>
      </fieldset>
    </div>
  )
}

// ref: 9465d3298849
