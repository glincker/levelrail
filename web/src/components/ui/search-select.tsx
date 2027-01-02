'use client'

import {
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import {
  CheckGlassIcon,
  ChevronDownGlassIcon,
  SearchGlassIcon,
} from '@thesvg/ui-react'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Input } from '@/components/ui/input'
import { ClipReveal } from '@/components/ui/ClipReveal'
import { cn } from '@/lib/utils'
import { matchesText } from '@/lib/textMatch'

export interface SearchSelectOption {
  value: string
  label: string
  /** Right-aligned secondary text such as a clock or an English name. */
  trailing?: string
  /** Extra text matched by the filter but not shown. */
  keywords?: string
  /** Options sharing a group id render under one heading, in order. */
  group?: string
}

export interface SearchSelectProps {
  options: readonly SearchSelectOption[]
  value: string
  onValueChange: (value: string) => void
  /** Heading text per group id. */
  groupLabels?: Readonly<Record<string, string>>
  id?: string
  ariaLabel?: string
  searchPlaceholder: string
  emptyMessage: string
  onOpenChange?: (open: boolean) => void
  /** Leading icon in the trigger. */
  icon?: ReactNode
  className?: string
}

/** SearchSelect is a type-to-filter listbox in a popover with a check on the active option. */
export function SearchSelect({
  options,
  value,
  onValueChange,
  groupLabels,
  id,
  ariaLabel,
  searchPlaceholder,
  emptyMessage,
  onOpenChange,
  icon,
  className,
}: SearchSelectProps) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [highlight, setHighlight] = useState<string>()
  const [list, setList] = useState<HTMLDivElement | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const listId = useId()

  const filtered = useMemo(() => {
    return options.filter((o) =>
      matchesText(
        search,
        o.label,
        o.trailing ?? '',
        o.keywords ?? '',
        o.group ? (groupLabels?.[o.group] ?? o.group) : '',
      ),
    )
  }, [options, search, groupLabels])

  const selected = options.find((o) => o.value === value)
  // Keep the same option active as live data changes its position.
  const highlighted = Math.max(
    0,
    filtered.findIndex((o) => o.value === highlight),
  )
  const optionId = (i: number) => `${listId}-opt-${i}`

  useLayoutEffect(() => {
    if (!open || !list) return
    if (highlighted === 0) {
      list.scrollTo?.({ top: 0 })
      return
    }
    list.querySelectorAll('[role="option"]')[highlighted]?.scrollIntoView?.({
      block: 'nearest',
    })
  }, [open, list, highlighted, search])

  const changeOpen = (next: boolean) => {
    setOpen(next)
    onOpenChange?.(next)
    if (next) {
      setSearch('')
      setHighlight(value)
    }
  }

  const commit = (option: SearchSelectOption | undefined) => {
    if (!option) return
    onValueChange(option.value)
    changeOpen(false)
  }

  const move = (index: number) => {
    const next = Math.min(Math.max(index, 0), filtered.length - 1)
    setHighlight(filtered[next]?.value)
  }

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.nativeEvent.isComposing || e.altKey || e.ctrlKey || e.metaKey) return
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault()
      move(highlighted + (e.key === 'ArrowDown' ? 1 : -1))
    } else if (e.key === 'PageDown' || e.key === 'PageUp') {
      e.preventDefault()
      const current = list?.querySelectorAll('[role="option"]')[highlighted]
      if (!list || !current) return
      const height = current.getBoundingClientRect().height
      const step = height
        ? Math.max(1, Math.floor(list.clientHeight / height))
        : 1
      move(highlighted + (e.key === 'PageDown' ? step : -step))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      if (!e.repeat) commit(filtered[highlighted])
    }
  }

  return (
    <Popover open={open} onOpenChange={changeOpen}>
      <PopoverTrigger
        id={id}
        role="combobox"
        aria-label={ariaLabel}
        onKeyDown={(e) => {
          if (!open && (e.key === 'ArrowDown' || e.key === 'ArrowUp')) {
            e.preventDefault()
            changeOpen(true)
          }
        }}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        className={cn(
          'flex h-9 w-full items-center gap-2 rounded-lg border border-input bg-transparent px-2.5 text-sm outline-none transition-colors hover:bg-muted/50 dark:border-transparent dark:bg-foreground/8 dark:hover:bg-foreground/12 focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50 motion-reduce:transition-none',
          className,
        )}
      >
        {icon}
        <span className="min-w-0 flex-1 truncate text-left">
          <ClipReveal text={selected?.label ?? value} />
          {selected?.label ?? value}
        </span>
        <ChevronDownGlassIcon
          className="size-5 shrink-0 text-muted-foreground"
          aria-hidden="true"
        />
      </PopoverTrigger>
      <PopoverContent
        align="end"
        initialFocus={inputRef}
        className="max-h-(--available-height) w-(--anchor-width) max-w-(--available-width) min-w-[min(18rem,var(--available-width))] p-1.5"
        onKeyDown={onKeyDown}
      >
        <div className="relative mb-1.5 shrink-0">
          <SearchGlassIcon
            className="pointer-events-none absolute top-1/2 left-2 size-5 -translate-y-1/2 text-muted-foreground"
            aria-hidden="true"
          />
          <Input
            ref={inputRef}
            value={search}
            role="searchbox"
            autoComplete="off"
            autoCorrect="off"
            spellCheck={false}
            aria-label={searchPlaceholder}
            aria-controls={listId}
            aria-activedescendant={
              filtered.length > 0 ? optionId(highlighted) : undefined
            }
            placeholder={searchPlaceholder}
            className="h-8 pl-9 text-sm"
            onChange={(e) => {
              setSearch(e.target.value)
              setHighlight(undefined)
            }}
          />
        </div>
        <div
          ref={setList}
          id={listId}
          role="listbox"
          aria-label={ariaLabel ?? searchPlaceholder}
          className="min-h-0 max-h-64 overflow-y-auto overscroll-contain"
        >
          {filtered.length === 0 ? (
            <p
              role="status"
              className="px-2 py-3 text-center text-xs text-muted-foreground"
            >
              {emptyMessage}
            </p>
          ) : (
            filtered.map((o, i) => (
              <div key={o.value}>
                {o.group && o.group !== filtered[i - 1]?.group ? (
                  <p
                    role="presentation"
                    className="px-2 pt-2 pb-1 text-xs font-medium text-muted-foreground"
                  >
                    {groupLabels?.[o.group] ?? o.group}
                  </p>
                ) : null}
                <div
                  id={optionId(i)}
                  role="option"
                  aria-selected={o.value === value}
                  tabIndex={-1}
                  onClick={() => commit(o)}
                  onMouseMove={() => setHighlight(o.value)}
                  className={cn(
                    'flex min-h-9 cursor-pointer items-center gap-2 rounded-md px-2 py-1 text-sm pointer-coarse:min-h-11',
                    i === highlighted && 'bg-muted',
                  )}
                >
                  <span className="min-w-0 flex-1 wrap-anywhere">
                    {o.label}
                  </span>
                  {o.trailing ? (
                    <span className="max-w-1/2 text-end text-xs wrap-anywhere text-muted-foreground tabular-nums">
                      {o.trailing}
                    </span>
                  ) : null}
                  <CheckGlassIcon
                    className={cn(
                      'size-5 shrink-0 text-primary',
                      o.value !== value && 'invisible',
                    )}
                    aria-hidden="true"
                  />
                </div>
              </div>
            ))
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
