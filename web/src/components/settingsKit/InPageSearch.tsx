import { useEffect, useId, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { filterSettings } from '../../lib/appSettingsIndex'
import { Kbd } from '../kit/Kbd'
import { ClipReveal } from '@/components/ui/ClipReveal'

export interface SearchableSetting {
  id: string
  title: string
  description: string
  keywords: string
}

function isTypingTarget(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  return (
    el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName)
  )
}

// "/" focuses it, Enter opens the first hit.
export function InPageSearch({
  label,
  items,
  onOpen,
}: {
  label: string
  items: readonly SearchableSetting[]
  onOpen: (id: string) => void
}) {
  const { t } = useTranslation('settingsKit')
  const inputId = useId()
  const inputRef = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const results = filterSettings(items, query)
  const searching = query.trim() !== ''

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== '/' || e.metaKey || e.ctrlKey || e.altKey) return
      if (isTypingTarget(e.target)) return
      e.preventDefault()
      inputRef.current?.focus()
    }
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
    }
  }, [])

  function open(id: string) {
    setQuery('')
    onOpen(id)
  }

  return (
    <div role="search" className="space-y-2">
      <Label htmlFor={inputId} className="sr-only">
        {label}
      </Label>
      <Input
        id={inputId}
        ref={inputRef}
        type="search"
        value={query}
        placeholder={t('search.placeholder', { label })}
        aria-keyshortcuts="/"
        onChange={(e) => {
          setQuery(e.target.value)
        }}
        onKeyDown={(e) => {
          const first = results[0]
          if (e.key !== 'Enter' || !first) return
          e.preventDefault()
          open(first.id)
        }}
      />
      <p role="status" className="sr-only">
        {searching ? t('search.count', { count: results.length }) : null}
      </p>
      {searching && results.length === 0 ? (
        <p className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
          {t('search.empty')}
          <Kbd keys={['⌘', 'K']} />
        </p>
      ) : null}
      {results.length > 0 ? (
        <ul
          aria-label={t('search.results')}
          className="max-h-72 divide-y divide-border overflow-y-auto rounded-lg border border-border bg-card"
        >
          {results.map((item) => (
            <li key={item.id}>
              <button
                type="button"
                onClick={() => {
                  open(item.id)
                }}
                className="block min-h-11 w-full px-3 py-1.5 text-left hover:bg-muted/60 focus-visible:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset"
              >
                <span className="block text-sm font-medium text-foreground">
                  {item.title}
                </span>
                <span className="block truncate text-xs text-muted-foreground">
                  <ClipReveal text={item.description} />
                  {item.description}
                </span>
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  )
}

// ref: ea7c878d2009
