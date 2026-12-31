import { toast } from '@/components/ui/toast'
import type { RemovalResult } from '../../queries/removalPlan'
import { DeleteIncomplete, type KeptVolumes } from './DeleteIncomplete'
import { RemovalLeftovers } from './RemovalPlan'

/** Says an approved delete left data or containers behind. It stays until closed, nothing else shows it. */
export function toastDeleteIncomplete(
  name: string,
  volumes: KeptVolumes,
  teardownPending: boolean,
): void {
  toast.add({
    title: name,
    description: (
      <DeleteIncomplete
        name={name}
        volumes={volumes}
        teardownPending={teardownPending}
      />
    ),
    type: 'warning',
    timeout: 0,
  })
}

/** Lists what a finished delete left behind. It stays until closed, nothing else shows it. */
export function toastLeftovers(
  name: string,
  results?: readonly RemovalResult[],
): void {
  if (!results?.length) return
  toast.add({
    title: name,
    description: <RemovalLeftovers results={results} />,
    type: 'warning',
    timeout: 0,
  })
}

// ref: 8aa2870b83c6
