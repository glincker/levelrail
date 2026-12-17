import { DatabaseExplorerPanel } from '../../dbviewer/DatabaseExplorerPanel'
import { DemoGate } from '../../demo/DemoUnavailable'

// Shared by the classic explorer route and the Canvas sheet.
export function DataTab({ name }: { name: string }) {
  return (
    <DemoGate reason="database">
      <DatabaseExplorerPanel databaseName={name} />
    </DemoGate>
  )
}

// ref: 65ad614730e9
