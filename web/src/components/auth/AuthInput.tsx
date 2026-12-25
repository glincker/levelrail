import { Children, type ComponentProps, type ReactNode } from 'react'
import { CircleCheckGlassIcon, type UserGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { Button } from '../ui/button'
import { Input } from '../ui/input'

// Wider than our own controls: browsers and password managers draw their icon at the edge of this padding.
const END_PADDING = [
  '',
  'pr-12 pointer-coarse:pr-16',
  'pr-20 max-sm:pr-24 pointer-coarse:pr-28',
  'pr-28 max-sm:pr-32 pointer-coarse:pr-40',
] as const

// Safari offers contacts on anything that looks like an email field, even with autocomplete off.
const NO_CONTACTS =
  '[&::-webkit-contacts-auto-fill-button]:hidden! [&::-webkit-credentials-auto-fill-button]:hidden!'

/** AuthInput is an Input with a leading glyph, controls at its end and a tick once the value is good. */
export function AuthInput({
  icon: Icon,
  actions,
  valid = false,
  className,
  ...props
}: ComponentProps<'input'> & {
  icon: typeof UserGlassIcon
  actions?: ReactNode
  valid?: boolean
}) {
  const ends = Children.toArray(actions).length + (valid ? 1 : 0)
  return (
    <div className="relative">
      <Input
        {...props}
        className={cn(
          'peer pl-9',
          END_PADDING[Math.min(ends, END_PADDING.length - 1)],
          props.autoComplete === 'off' && NO_CONTACTS,
          className,
        )}
      />
      <Icon
        aria-hidden="true"
        className="pointer-events-none absolute top-1/2 left-2.5 size-4.5 -translate-y-1/2 text-muted-foreground peer-focus-visible:text-foreground"
      />
      <div className="absolute inset-y-0 right-1 flex items-center gap-0.5">
        {valid ? (
          <CircleCheckGlassIcon
            aria-hidden="true"
            className="pointer-events-none mx-1 size-4.5 text-tone-success"
          />
        ) : null}
        {actions}
      </div>
    </div>
  )
}

/** AuthInputAction is one icon button inside an AuthInput. Focus stays in the field on a pointer press. */
export function AuthInputAction({
  icon: Icon,
  label,
  pressed,
  onClick,
}: {
  icon: typeof UserGlassIcon
  label: string
  pressed?: boolean
  onClick: () => void
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon-sm"
      aria-label={label}
      aria-pressed={pressed}
      title={label}
      onMouseDown={(e) => {
        e.preventDefault()
      }}
      onClick={onClick}
    >
      <Icon aria-hidden="true" className="size-4.5" />
    </Button>
  )
}

// ref: 306363a2cece
