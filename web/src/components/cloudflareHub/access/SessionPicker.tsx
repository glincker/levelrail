import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { accessChipClass, SESSION_CHIPS, sessionValid } from './accessModel'

export function SessionPicker({
  value,
  onChange,
}: Readonly<{ value: string; onChange: (v: string) => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const bad = !sessionValid(value)
  return (
    <div className="grid gap-1">
      <div
        role="group"
        aria-label={t('access.session')}
        className="flex flex-wrap items-center gap-1.5"
      >
        <span className="text-sm">{t('access.session')}</span>
        {SESSION_CHIPS.map((c) => (
          <button
            key={c.value}
            type="button"
            aria-pressed={value === c.value}
            className={accessChipClass(value === c.value)}
            onClick={() => onChange(c.value)}
          >
            {c.label}
          </button>
        ))}
        <Input
          value={value}
          aria-label={t('access.sessionCustom')}
          aria-invalid={bad}
          className="h-7 w-24 font-mono"
          autoComplete="off"
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
        />
      </div>
      {bad ? (
        <p className="text-xs text-destructive">{t('access.sessionInvalid')}</p>
      ) : null}
    </div>
  )
}

// ref: 2b466c64283e
