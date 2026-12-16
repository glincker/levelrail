import { useApp } from '../../../queries/apps'
import { DeploySettingsIndex } from '../../deploySettings/DeploySettingsIndex'

// Same grouped settings as the app page; each row opens its sheet over the canvas.
export function InspectorSettingsTab({ appName }: { appName: string }) {
  const { data: app } = useApp(appName)
  return <DeploySettingsIndex key={appName} app={app} />
}

// ref: 06c29a93bca8
