import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { scorePassword, type PasswordScore } from '../../lib/passwordStrength'

const TONE: Record<PasswordScore, string> = {
  0: 'bg-muted',
  1: 'bg-tone-danger-solid',
  2: 'bg-tone-warning-solid',
  3: 'bg-tone-success-solid',
  4: 'bg-tone-success-solid',
}

/** PasswordStrengthBar is the one line meter for the first run form, without the settings catalogue. */
export function PasswordStrengthBar({ password }: { password: string }) {
  const { t } = useTranslation('signIn')
  const score = scorePassword(password)
  const level = t(`register.strength.level${score}`)
  return (
    <div className="flex h-5 items-center gap-2">
      <div
        role="meter"
        aria-label={t('register.strength.label')}
        aria-valuemin={0}
        aria-valuemax={4}
        aria-valuenow={score}
        aria-valuetext={level}
        className="flex flex-1 gap-1"
      >
        {[1, 2, 3, 4].map((n) => (
          <span
            key={n}
            className={cn(
              'h-1 flex-1 rounded-full transition-colors motion-reduce:transition-none',
              n <= score ? TONE[score] : 'bg-muted',
            )}
          />
        ))}
      </div>
      <span aria-hidden="true" className="text-xs text-muted-foreground">
        {level}
      </span>
    </div>
  )
}

// ref: edd46f1732a9
