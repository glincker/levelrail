import { UpgradePreflight } from '../UpgradePreflight'
import { UpgradeAttempts } from '../UpgradeAttempts'
import { RestorePoints } from '../RestorePoints'
import { ServerReadiness } from '../ServerReadiness'
import { ReleaseHistory } from '../ReleaseHistory'
import { UpgradeHistory } from '../UpgradeHistory'
import { PostUpgradeVerify } from '../PostUpgradeVerify'
import { MirrorHealthPanel } from './MirrorHealthPanel'
import { SkippedNotes } from './SkippedNotes'

// One lazy module so the collapsed sections stay out of the route chunk.
export function HistoryBody({ currentVersion }: { currentVersion: string }) {
  return (
    <>
      <UpgradeAttempts currentVersion={currentVersion} />
      <UpgradeHistory />
      <PostUpgradeVerify />
    </>
  )
}

export function SkippedBody() {
  return <SkippedNotes />
}

export function ChecksBody() {
  return (
    <>
      <UpgradePreflight hideEdgeGuidance />
      <ServerReadiness />
      <MirrorHealthPanel />
    </>
  )
}

export function RestoreBody() {
  return (
    <>
      <ReleaseHistory />
      <RestorePoints />
    </>
  )
}

// ref: 3bcbb11728cb
