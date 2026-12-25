import { useTranslation } from 'react-i18next'
import {
  CircleQuestionMarkGlassIcon,
  FileTextGlassIcon,
  LayersGlassIcon,
  RocketGlassIcon,
  SearchGlassIcon,
  SettingsGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { rise } from './rise'

const LINES = [
  { id: 'apps', Icon: LayersGlassIcon },
  { id: 'search', Icon: SearchGlassIcon },
  { id: 'logs', Icon: FileTextGlassIcon },
  { id: 'templates', Icon: RocketGlassIcon },
  { id: 'settings', Icon: SettingsGlassIcon },
  { id: 'help', Icon: CircleQuestionMarkGlassIcon },
] as const

/** TourStep tells a new user where the main things are. */
export function TourStep() {
  const { t } = useTranslation('onboarding')
  return (
    <ul className="grid gap-3 sm:grid-cols-3">
      {LINES.map(({ id, Icon }, i) => (
        <li
          key={id}
          className={cn(
            'flex gap-3 rounded-2xl bg-foreground/4 p-4 text-base sm:min-h-36 sm:flex-col',
            rise(i),
          )}
        >
          <Icon aria-hidden="true" className="size-8 shrink-0 text-brand" />
          {t(`tour.${id}`)}
        </li>
      ))}
    </ul>
  )
}

// ref: 1c44e6b3865e
