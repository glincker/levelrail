import { useComposePreview } from '../queries/composeStack'
import type { PortChoice } from '../types/composeChoices'
import { useDebouncedValue } from './useDebouncedValue'

const PREVIEW_DEBOUNCE_MS = 600

// Callers with the same file and choices share one request.
export function useComposeCheck(
  composeYaml: string,
  choices: PortChoice[],
  app?: string,
) {
  const body = useDebouncedValue(composeYaml, PREVIEW_DEBOUNCE_MS)
  const preview = useComposePreview(body, [], app, choices)
  // A file that does not parse keeps the server's own error flow on deploy.
  const blocked =
    preview.data?.valid === true && preview.data.verdict === 'blocked'
  return { body, preview, blocked }
}

// ref: 16cab4cf513b
