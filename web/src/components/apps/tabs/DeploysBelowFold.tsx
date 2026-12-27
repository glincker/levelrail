import { BuildLimitsCard } from '../../BuildLimitsCard'
import { ScheduledDeploysList } from '../../deploy/ScheduledDeploysList'
import { CardSkeleton } from '@/components/ui/card-skeleton'
import { useInView } from '../../../hooks/useInView'

/** Cards under the history, fetched only once scrolled near. */
export function DeploysBelowFold({ appName }: { appName: string }) {
  const { ref, seen } = useInView<HTMLDivElement>()
  return (
    <div ref={ref} className="space-y-6">
      {seen ? (
        <>
          <ScheduledDeploysList appName={appName} />
          <BuildLimitsCard appName={appName} />
        </>
      ) : (
        // Keeps the #build-limits deep link target before the card mounts.
        <div id="build-limits">
          <CardSkeleton titleWidth="w-44" rows={3} />
        </div>
      )}
    </div>
  )
}

// ref: d6fe256ddff2
