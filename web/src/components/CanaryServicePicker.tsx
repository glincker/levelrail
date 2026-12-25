import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'

interface SharedService {
  name: string
  service: string
  active: boolean
}

/** What the picker says; the canary texts are the default. */
export interface ServicePickerText {
  label: string
  hint: string
  running: (service: string) => string
}

/** CanaryServicePicker chooses one service of a shared repository, for a canary or a trial. */
export function CanaryServicePicker({
  services,
  selected,
  onSelect,
  text,
}: {
  services: SharedService[]
  selected: string
  onSelect: (appName: string) => void
  text?: ServicePickerText
}) {
  const { t } = useTranslation('deploys')
  return (
    <div className="space-y-1.5">
      <div
        className="flex flex-wrap gap-1.5"
        role="group"
        aria-label={text?.label ?? t('canary.servicesLabel')}
      >
        {services.map((s) => (
          <Button
            key={s.name}
            type="button"
            size="sm"
            variant={s.name === selected ? 'secondary' : 'outline'}
            aria-pressed={s.name === selected}
            onClick={() => onSelect(s.name)}
          >
            {s.active
              ? (text?.running(s.service) ??
                t('canary.serviceRunning', { service: s.service }))
              : s.service}
          </Button>
        ))}
      </div>
      <p className="text-xs text-muted-foreground">
        {text?.hint ?? t('canary.servicesHint')}
      </p>
    </div>
  )
}

// ref: e2d8b77043a9
