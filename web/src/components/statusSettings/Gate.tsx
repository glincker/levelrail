import { useId, type ReactNode } from 'react'

/** Disables an action with the reason in view; the server stays the real gate. */
export function Gate({
  reason,
  children,
}: {
  reason: string | null
  children: (props: {
    disabled: boolean
    describedBy: string | undefined
  }) => ReactNode
}) {
  const id = useId()
  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      {children({
        disabled: reason !== null,
        describedBy: reason === null ? undefined : id,
      })}
      {reason === null ? null : (
        <span id={id} className="text-xs text-muted-foreground">
          {reason}
        </span>
      )}
    </span>
  )
}

// ref: 4db0c122c688
