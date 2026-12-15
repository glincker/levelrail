import { HubConnectCard } from '@/components/hubWrite/HubConnectCard'
import { useConnectHetzner, type HetznerStatus } from '@/queries/hetznerHub'
import { useHetznerT } from './hetznerFormat'

export function ConnectCard({
  help,
  canWrite,
}: Readonly<{ help: HetznerStatus['help']; canWrite: boolean }>) {
  const connect = useConnectHetzner()
  return (
    <HubConnectCard
      t={useHetznerT()}
      help={help}
      canWrite={canWrite}
      connect={connect}
    />
  )
}

// ref: 58a0a9e928f1

// ref: 2aa91c9b7ee9
