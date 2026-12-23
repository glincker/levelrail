import { useTranslation } from 'react-i18next'
import { CircleCheckGlassIcon } from '@thesvg/ui-react'

const LINES = ['apps', 'search', 'help'] as const

/** TourStep tells an invited user where the main things are. */
export function TourStep() {
  const { t } = useTranslation('onboarding')
  return (
    <ul className="space-y-2.5">
      {LINES.map((line) => (
        <li key={line} className="flex items-start gap-2.5 text-sm">
          <CircleCheckGlassIcon
            aria-hidden="true"
            className="mt-0.5 size-4.5 shrink-0 text-tone-success"
          />
          {t(`tour.${line}`)}
        </li>
      ))}
    </ul>
  )
}

// ref: 1c44e6b3865e
