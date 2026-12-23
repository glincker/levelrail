import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'

// Never hide a failure silently: the chip stays while anything is hidden and
// turns danger toned when a hidden node is failing. Click shows them all.
export function InfraCanvasHiddenChip({
  hidden,
  failing,
  onReveal,
  floating = false,
}: {
  hidden: number
  failing: number
  onReveal: () => void
  floating?: boolean
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  if (hidden === 0) return null
  const label =
    failing > 0
      ? t('layers.chipFailing', { count: hidden, failing })
      : t('layers.chip', { count: hidden })
  return (
    <button
      type="button"
      onClick={onReveal}
      aria-label={t('layers.chipAction', { label })}
      title={t('layers.chipAction', { label })}
      className={cn(
        'inline-flex h-7 items-center rounded-full border px-2.5 text-xs font-medium outline-none focus-visible:ring-2 focus-visible:ring-(--glinr-accent-solid) max-sm:h-11',
        failing > 0
          ? cn(TONE.danger.soft, TONE.danger.border, TONE.danger.text)
          : 'border-border bg-card text-muted-foreground hover:text-foreground',
        !floating && 'max-sm:hidden',
        floating && 'absolute right-3 top-3 z-10',
      )}
    >
      {label}
    </button>
  )
}

// ref: 251681919c59
