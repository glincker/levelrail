import { useState } from 'react'

// Substring filter over a list already in memory; show the box only when there is something to narrow.
export function useListFilter<T>(items: T[], text: (item: T) => string) {
  const [query, setQuery] = useState('')
  const q = query.trim().toLowerCase()
  const shown = q
    ? items.filter((item) => text(item).toLowerCase().includes(q))
    : items
  return { query, setQuery, shown, filterable: items.length > 1 }
}

// ref: 8e814d494251
