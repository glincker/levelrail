import type { RefObject } from 'react'
import { SearchGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Input } from './ui/input'

export function LogSearchInput({
  inputRef,
  query,
  setQuery,
  placeholder,
  label,
  clearLabel,
  describedBy,
}: {
  inputRef: RefObject<HTMLInputElement | null>
  query: string
  setQuery: (value: string) => void
  placeholder: string
  label: string
  clearLabel: string
  describedBy?: string
}) {
  function clear() {
    setQuery('')
    inputRef.current?.focus()
  }
  return (
    <div className="relative mt-3">
      <SearchGlassIcon
        className="pointer-events-none absolute top-1/2 left-2.5 size-5 -translate-y-1/2 text-muted-foreground"
        aria-hidden="true"
      />
      <Input
        ref={inputRef}
        value={query}
        onChange={(event) => setQuery(event.target.value)}
        onKeyDown={(event) => {
          if (event.key !== 'Escape' || !query || event.nativeEvent.isComposing)
            return
          event.stopPropagation()
          event.preventDefault()
          clear()
        }}
        spellCheck={false}
        autoCapitalize="none"
        autoCorrect="off"
        placeholder={placeholder}
        aria-label={label}
        aria-describedby={describedBy}
        className="pr-10 pl-9 font-mono"
      />
      {query ? (
        <button
          type="button"
          onClick={clear}
          aria-label={clearLabel}
          className="absolute top-1/2 right-1 grid size-8 -translate-y-1/2 place-items-center rounded-inner text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
        >
          <XGlassIcon className="size-5" aria-hidden="true" />
        </button>
      ) : null}
    </div>
  )
}

// ref: 10f720b23715
