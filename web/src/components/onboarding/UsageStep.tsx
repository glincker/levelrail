import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useUiMode } from '@/hooks/useUiMode'
import { modeSuggestionQueryOptions } from '@/queries/modeSuggestion'
import { ModePicker } from '../mode/ModePicker'

/** UsageStep asks how Levelrail is used; Continue without picking keeps Everything. */
export default function UsageStep() {
  const { t } = useTranslation('onboarding')
  const { mode } = useUiMode()
  const detected = useQuery(modeSuggestionQueryOptions(useIsRoot())).data?.mode
  return (
    <div className="space-y-3">
      <ModePicker
        key={mode ?? 'unset'}
        current={mode}
        detected={detected}
        onDone={() => undefined}
      />
      <p className="text-xs text-muted-foreground">{t('usage.later')}</p>
    </div>
  )
}

// ref: 3c033861ec0b
