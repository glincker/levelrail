import { useQuery } from '@tanstack/react-query'
import { appDetailQueryOptions } from '../../queries/apps'
import { RegistryLoginFix } from './RegistryLoginFix'

export function ImagePullFix({ appName }: { appName: string }) {
  const app = useQuery(appDetailQueryOptions(appName))
  if (!app.data?.image) return null
  return (
    <RegistryLoginFix appName={appName} image={app.data.image} offerRedeploy />
  )
}

// ref: 828f88beae70
