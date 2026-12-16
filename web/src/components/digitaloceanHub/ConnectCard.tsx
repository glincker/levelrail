import { HubConnectCard } from '@/components/hubWrite/HubConnectCard'
import { useConnectDo, type DoStatus } from '@/queries/digitaloceanHub'
import { useDoT } from './doFormat'

export function ConnectCard({
  help,
  canWrite,
}: Readonly<{ help: DoStatus['help']; canWrite: boolean }>) {
  const connect = useConnectDo()
  return (
    <HubConnectCard
      t={useDoT()}
      help={help}
      canWrite={canWrite}
      connect={connect}
    />
  )
}

// ref: d47938721843
