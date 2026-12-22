import {
  forwardRef,
  useId,
  useState,
  type ComponentPropsWithoutRef,
  type ReactNode,
} from 'react'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { TruncatedText } from '@/components/ui/TruncatedText'

export interface SuggestItem {
  key: string
  /** What the field gets when the row is picked. */
  value: string
  /** What the row shows; defaults to value. */
  label?: string
  /** Put the caret at the start after picking, for a suffix the user completes. */
  caretStart?: boolean
  /** A few words on why it is offered. */
  reason: ReactNode
  icon?: ReactNode
  /** Live state, such as a StatusPill. */
  status?: ReactNode
}

export interface SuggestInputProps extends Omit<
  ComponentPropsWithoutRef<typeof Input>,
  'onSelect'
> {
  items: readonly SuggestItem[]
  onPick: (item: SuggestItem) => void
  listLabel: string
}

/** A free text field with a listbox of real candidates (ARIA combobox, list autocomplete). */
export const SuggestInput = forwardRef<HTMLInputElement, SuggestInputProps>(
  function SuggestInput(
    {
      items,
      onPick,
      listLabel,
      className,
      onFocus,
      onBlur,
      onKeyDown,
      ...rest
    },
    ref,
  ) {
    const listId = useId()
    const [open, setOpen] = useState(false)
    const [active, setActive] = useState(-1)
    const shown = open && items.length > 0
    const activeItem = shown && active >= 0 ? items[active] : undefined

    const pick = (item: SuggestItem) => {
      onPick(item)
      setOpen(false)
      setActive(-1)
    }

    return (
      <div className={cn('relative', className)}>
        <Input
          ref={ref}
          role="combobox"
          autoComplete="off"
          aria-autocomplete="list"
          aria-expanded={shown}
          aria-controls={listId}
          aria-activedescendant={
            activeItem ? `${listId}-${activeItem.key}` : undefined
          }
          {...rest}
          onFocus={(e) => {
            setOpen(true)
            onFocus?.(e)
          }}
          onBlur={(e) => {
            setOpen(false)
            setActive(-1)
            onBlur?.(e)
          }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
              e.preventDefault()
              setOpen(true)
              const step = e.key === 'ArrowDown' ? 1 : -1
              setActive((i) =>
                items.length === 0
                  ? -1
                  : (i + step + items.length) % items.length,
              )
            } else if (e.key === 'Enter' && activeItem) {
              e.preventDefault()
              pick(activeItem)
            } else if (e.key === 'Escape' && shown) {
              e.preventDefault()
              setOpen(false)
            } else {
              setActive(-1)
            }
            onKeyDown?.(e)
          }}
        />
        <ul
          id={listId}
          role="listbox"
          aria-label={listLabel}
          hidden={!shown}
          className="absolute inset-x-0 top-full z-20 mt-1 max-h-72 min-w-64 overflow-y-auto rounded-lg border border-border bg-popover p-1 shadow-floating"
        >
          {items.map((item, i) => (
            <li
              key={item.key}
              id={`${listId}-${item.key}`}
              role="option"
              aria-selected={i === active}
              onMouseDown={(e) => {
                e.preventDefault()
              }}
              onClick={() => {
                pick(item)
              }}
              onMouseEnter={() => {
                setActive(i)
              }}
              className={cn(
                'flex min-h-10 cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-sm',
                i === active && 'bg-muted',
              )}
            >
              {item.icon ? (
                <span
                  aria-hidden="true"
                  className="flex size-6 shrink-0 items-center justify-center rounded-md bg-muted/60 text-muted-foreground"
                >
                  {item.icon}
                </span>
              ) : null}
              <span className="min-w-0 flex-1">
                <TruncatedText
                  as="span"
                  text={item.label ?? item.value}
                  className="block truncate font-mono text-foreground"
                />
                <span className="block truncate text-xs text-muted-foreground">
                  {item.reason}
                </span>
              </span>
              {item.status ? (
                <span className="shrink-0">{item.status}</span>
              ) : null}
            </li>
          ))}
        </ul>
      </div>
    )
  },
)

// ref: 07639ff18575
