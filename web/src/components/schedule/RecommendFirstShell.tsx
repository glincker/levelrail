import { useId, type FormEvent, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'

/** RecommendFirstShell shows the recommended choices, an Advanced toggle for the raw form, and a sticky action footer. */
export function RecommendFirstShell({
  label,
  recommended,
  advanced,
  footer,
  advancedOpen,
  onAdvancedChange,
  advancedLabel,
  onSubmit,
  bare = false,
}: {
  label: string
  recommended: ReactNode
  advanced: ReactNode
  /** Omit when the host dialog renders its own footer. */
  footer?: ReactNode
  advancedOpen: boolean
  onAdvancedChange: (open: boolean) => void
  advancedLabel: string
  onSubmit: () => void
  /** Render a div instead of a form, for dialogs that already own a form element. */
  bare?: boolean
}) {
  const panelId = useId()
  const Root = bare ? 'div' : 'form'
  return (
    <Root
      aria-label={label}
      onSubmit={
        bare
          ? undefined
          : (e: FormEvent) => {
              e.preventDefault()
              onSubmit()
            }
      }
      className={bare ? 'space-y-3' : 'space-y-3 border-t border-border pt-3'}
    >
      {recommended}
      <div>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          aria-expanded={advancedOpen}
          aria-controls={panelId}
          onClick={() => {
            onAdvancedChange(!advancedOpen)
          }}
        >
          {advancedLabel}
        </Button>
        <div id={panelId} hidden={!advancedOpen} className="pt-2">
          {advancedOpen ? advanced : null}
        </div>
      </div>
      {footer ? (
        <DialogFooter className="bottom-0 mx-0 mb-0 last:mb-0 flex-row flex-wrap items-center justify-end gap-2 p-0 py-2">
          {footer}
        </DialogFooter>
      ) : null}
    </Root>
  )
}

// ref: 7f0e65407f41
