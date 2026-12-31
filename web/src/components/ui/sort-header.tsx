import { ChevronDownGlassIcon, ChevronUpGlassIcon } from '@thesvg/ui-react'

// The header cell carries aria-sort; sortedLabel adds text for tables that do not.
export function SortHeader({
  label,
  dir,
  sortedLabel,
  onSort,
}: {
  label: string
  dir: 'asc' | 'desc' | null
  sortedLabel?: string
  onSort: () => void
}) {
  const Icon = dir === 'desc' ? ChevronDownGlassIcon : ChevronUpGlassIcon
  return (
    <button
      type="button"
      className="inline-flex items-center gap-1 rounded-sm font-medium hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      onClick={onSort}
    >
      {label}
      {dir ? (
        <>
          <Icon className="size-4" aria-hidden="true" />
          {sortedLabel ? <span className="sr-only">{sortedLabel}</span> : null}
        </>
      ) : null}
    </button>
  )
}
