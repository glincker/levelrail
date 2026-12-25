import * as React from 'react'
import { useSearch, useSearchSuggest } from '../queries/search'
import { parseMode } from '../lib/paletteMode'
import {
  buildServerQuery,
  mergeChips,
  parseInput,
  trailingToken,
  type Chip,
} from '../lib/paletteQuery'

const DEBOUNCE_MS = 100
const SEARCH_LIMIT = 60
const MIN_SUGGEST_VALUE = 1

function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = React.useState(value)
  React.useEffect(() => {
    const id = window.setTimeout(() => setV(value), ms)
    return () => window.clearTimeout(id)
  }, [value, ms])
  return v
}

// Input state (chips plus free text) and the debounced server search for the palette.
export function usePaletteSearch(open: boolean, pageContext?: string) {
  const [chips, setChips] = React.useState<Chip[]>([])
  const [text, setText] = React.useState('')
  const [dropped, setDropped] = React.useState<string>()
  const context = pageContext === dropped ? undefined : pageContext

  const serverQuery = buildServerQuery(chips, text)
  const debounced = useDebounced(serverQuery, DEBOUNCE_MS)
  const inMode = parseMode(text) !== null
  const search = useSearch(
    { q: debounced, limit: SEARCH_LIMIT, context },
    open && debounced !== '' && !inMode,
  )

  const token = trailingToken(text)
  const suggestQuery =
    token?.key && token.value.length >= MIN_SUGGEST_VALUE
      ? `${token.key}:${token.value}`
      : ''
  const debouncedSuggest = useDebounced(suggestQuery, DEBOUNCE_MS)
  const suggest = useSearchSuggest(
    debouncedSuggest,
    open && debouncedSuggest !== '' && debouncedSuggest === suggestQuery,
  )

  const setInput = React.useCallback((value: string) => {
    const parsed = parseInput(value)
    if (parsed.chips.length > 0) {
      setChips((prev) => mergeChips(prev, parsed.chips))
    }
    setText(parsed.text)
  }, [])

  const reset = React.useCallback(() => {
    setChips([])
    setText('')
    setDropped(undefined)
  }, [])

  const dropContext = React.useCallback(
    () => setDropped(pageContext),
    [pageContext],
  )

  const removeChip = React.useCallback((chip: Chip) => {
    setChips((prev) =>
      prev.filter((c) => !(c.key === chip.key && c.value === chip.value)),
    )
  }, [])

  const popChip = React.useCallback(() => {
    setChips((prev) => prev.slice(0, -1))
  }, [])

  // Replaces the whole input, e.g. when a saved or recent search is picked.
  const applyQuery = React.useCallback((q: string) => {
    const parsed = parseInput(`${q} `)
    setChips(parsed.chips)
    setText(parsed.text)
  }, [])

  const acceptScope = React.useCallback((chip: Chip) => {
    setChips((prev) => mergeChips(prev, [chip]))
    setText((prev) => {
      const t = trailingToken(prev)
      return t ? prev.slice(0, t.start) : prev
    })
  }, [])

  const suggestData = suggest.data
  // Hits for an earlier query must never be shown as answers to this one.
  const stale = debounced !== serverQuery || Boolean(search.isPlaceholderData)
  const interpretation =
    stale || search.isError || serverQuery === ''
      ? undefined
      : search.data?.interpretation
  return React.useMemo(
    () => ({
      interpretation,
      chips,
      text,
      serverQuery,
      search,
      stale,
      suggestions: Array.isArray(suggestData) ? suggestData : [],
      token,
      setInput,
      reset,
      removeChip,
      popChip,
      applyQuery,
      acceptScope,
      dropContext,
    }),
    [
      interpretation,
      chips,
      text,
      serverQuery,
      search,
      stale,
      suggestData,
      token,
      setInput,
      reset,
      removeChip,
      popChip,
      applyQuery,
      acceptScope,
      dropContext,
    ],
  )
}
