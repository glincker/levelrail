import { useTranslation } from 'react-i18next'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { LANDING, landingFor } from './preferenceOptions'

/** LandingSelect picks the page Levelrail opens after sign-in. */
export function LandingSelect({
  id,
  value,
  onChange,
  hideIcon = false,
}: {
  id: string
  value: string
  onChange: (next: string) => void
  /** For a narrow row that already shows the page's icon. */
  hideIcon?: boolean
}) {
  const { t } = useTranslation('account')
  return (
    <Select
      value={value in LANDING ? value : ''}
      onValueChange={(v) => {
        if (typeof v === 'string') onChange(v)
      }}
    >
      <SelectTrigger id={id} className="h-9 w-full">
        <SelectValue>
          {(v: string) => {
            const item = landingFor(v)
            return (
              <span className="flex min-w-0 items-center gap-2">
                {hideIcon ? null : item.icon}
                <span className="truncate">
                  <ClipReveal text={t(item.label)} />
                  {t(item.label)}
                </span>
              </span>
            )
          }}
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        {Object.entries(LANDING).map(([path, item]) => (
          <SelectItem key={path || 'default'} value={path}>
            <span className="flex items-center gap-2">
              {item.icon}
              <span className="flex flex-col">
                <span>{t(item.label)}</span>
                <span className="text-xs text-muted-foreground">
                  {t(item.hint)}
                </span>
              </span>
            </span>
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
