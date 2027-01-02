import { useState } from 'react'
import {
  useInstaboxTemplates,
  type InstaboxTemplate,
} from '../../queries/instabox'

/** The chosen template if it can start, else the default, else the first. */
function pickTemplate(templates: InstaboxTemplate[], chosen: string) {
  const usable = templates.filter((x) => x.available)
  return (
    usable.find((x) => x.template_id === chosen) ??
    usable.find((x) => x.default) ??
    usable.at(0)
  )
}

export function useTemplateChoice(account: string) {
  const query = useInstaboxTemplates(account)
  const [chosen, setChosen] = useState('')
  // Old versions only add noise to the list.
  const templates = (query.data ?? []).filter((x) => x.latest || x.default)
  const selected = pickTemplate(templates, chosen)
  return {
    templates,
    selected,
    choose: setChosen,
    // A failed list must not stop a box: the server then uses its default.
    loading: query.isPending && query.failureCount === 0,
    error: query.data ? null : query.error,
    retry: () => void query.refetch(),
    /** Merged into the create request. Empty leaves the choice to InstaBox. */
    request:
      selected && !selected.default
        ? { template_id: selected.template_id }
        : {},
  }
}

export type TemplateChoice = ReturnType<typeof useTemplateChoice>

// ref: 96b124ff0a39
