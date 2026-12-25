import type { AppListEntry } from '../../types/appDetail'
import { useUrlReachability } from '../overview/useUrlReachability'
import { AppQrPanel } from './AppQrPanel'

// Reachability is queried here so cards cost nothing until the popover opens.
export default function CardQrContent({
  app,
  url,
}: Readonly<{ app: AppListEntry; url: string }>) {
  const { reach, shareUrl } = useUrlReachability(app, url)
  return (
    <AppQrPanel
      appName={app.name}
      url={url}
      shareUrl={shareUrl}
      reach={reach}
    />
  )
}

// ref: dea9b2de19cb
