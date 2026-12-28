import { WrenchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useApplyFix } from '../../queries/fixit'
import { SWAP_FIX_ID } from './useSwapAvailable'

export interface SwapRetryFixProps {
  onRetry: () => void
}

/** Adds the swap file, then runs the deploy again only if it took. */
export function SwapRetryFix({ onRetry }: SwapRetryFixProps) {
  const t = useUntypedNamespaceT('connectSetup')
  const apply = useApplyFix()
  return (
    <Button
      type="button"
      size="sm"
      disabled={apply.isPending}
      onClick={() => {
        apply.mutate(
          { id: SWAP_FIX_ID },
          {
            onSuccess: (result) => {
              if (result.outcome === 'fixed') onRetry()
              else toast.add({ title: result.detail, type: 'error' })
            },
            onError: (error) => {
              toast.add({ title: error.message, type: 'error' })
            },
          },
        )
      }}
    >
      <WrenchGlassIcon size="1.4em" aria-hidden="true" />
      {t(
        apply.isPending ? 'deployNext.swap.working' : 'deployNext.swap.action',
      )}
    </Button>
  )
}

// ref: 296fc5c5fdc9
