import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { readRemember, writeRemember } from './rememberChoice'

/** The Keep me signed in choice, kept in a cookie so every way to sign in carries it, a provider redirect included. */
export function KeepSignedIn({ days }: { days: number }) {
  const { t, i18n } = useTranslation('signIn')
  const id = useId()
  const [checked, setChecked] = useState(readRemember)
  if (days <= 0) return null
  const span = new Intl.NumberFormat(i18n.language, {
    style: 'unit',
    unit: 'day',
    unitDisplay: 'long',
  }).format(days)
  return (
    <div className="flex items-start gap-2 text-sm">
      <Checkbox
        id={id}
        className="mt-0.5"
        aria-describedby={`${id}-hint`}
        checked={checked}
        onCheckedChange={(next) => {
          setChecked(next)
          writeRemember(next)
        }}
      />
      <div>
        <label htmlFor={id}>{t('login.remember')}</label>
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {t('login.rememberHint', { days: span })}
        </p>
      </div>
    </div>
  )
}
