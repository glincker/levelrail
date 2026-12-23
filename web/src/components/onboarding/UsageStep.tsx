import { useQuery } from '@tanstack/react-query'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useUiMode } from '@/hooks/useUiMode'
import { modeSuggestionQueryOptions } from '@/queries/modeSuggestion'
import { ModePicker } from '../mode/ModePicker'

/** UsageStep asks how Levelrail is used; Continue without picking keeps Everything. */
export default function UsageStep() {
  const { mode } = useUiMode()
  const detected = useQuery(modeSuggestionQueryOptions(useIsRoot())).data?.mode
  return (
    <ModePicker
      key={mode ?? 'unset'}
      current={mode}
      detected={detected}
      onDone={() => undefined}
    />
  )
}

// ref: 3c033861ec0b
