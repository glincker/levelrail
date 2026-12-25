import { useTranslation } from 'react-i18next'
import { InfoTip } from '@/components/ui/info-tip'
import { NumberStepper } from '@/components/ui/number-stepper'
import { SegmentedControl } from '@/components/ui/segmented-control'
import type { SessionOnLimit } from '@/queries/sessionPolicy'
import { SESSIONS_MAX } from './policyModel'

const FIRST_CAP = 5

/** Sessions per person: no limit, or a stepper, plus what happens over the limit when the caller can choose it. */
export function SessionCap({
  value,
  onChange,
  onLimit,
  onLimitChange,
}: {
  value: number
  onChange: (value: number) => void
  onLimit?: SessionOnLimit
  onLimitChange?: (value: SessionOnLimit) => void
}) {
  const { t } = useTranslation('sso')
  const label = t('policy.maxSessions')
  return (
    <div className="space-y-2">
      <p className="flex items-center gap-1 text-sm font-medium">
        {label}
        <InfoTip label={t('policy.form.about', { name: label })}>
          {t('policy.form.sessionsInfo')}
        </InfoTip>
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <SegmentedControl
          aria-label={label}
          value={value > 0 ? 'limit' : 'none'}
          onValueChange={(next) => onChange(next === 'none' ? 0 : FIRST_CAP)}
          options={[
            { value: 'none', label: t('policy.form.noLimit') },
            { value: 'limit', label: t('policy.form.limit') },
          ]}
        />
        {value > 0 ? (
          <NumberStepper
            label={label}
            value={value}
            onChange={onChange}
            min={1}
            max={SESSIONS_MAX}
          />
        ) : null}
        {value > 0 && onLimit && onLimitChange ? (
          <SegmentedControl
            aria-label={t('policy.onLimit')}
            value={onLimit}
            onValueChange={onLimitChange}
            options={[
              { value: 'evict_oldest', label: t('policy.form.evict') },
              { value: 'reject', label: t('policy.form.reject') },
            ]}
          />
        ) : null}
      </div>
    </div>
  )
}
