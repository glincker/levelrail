import { AppTerminal } from '../../AppTerminal'
import { ExecPanel } from '../../ExecPanel'
import { RunCommandCard } from '../../RunCommandCard'
import { ExecAccessCard } from '../../ExecAccessCard'
import { useExecAccess } from '../../../queries/execAccess'
import { DemoGate } from '../../demo/DemoUnavailable'

// Shared by the classic exec route and the canvas sheet. The per-app opt-out
// is read once and passed down so the cards stay plain rendering.
export function ExecTab({ name }: { name: string }) {
  const execAccess = useExecAccess(name)
  const enabled = execAccess.data.enabled

  return (
    <DemoGate reason="terminal">
      <div className="space-y-4">
        <ExecAccessCard appName={name} />
        <AppTerminal name={name} execEnabled={enabled} />
        <ExecPanel name={name} execEnabled={enabled} />
        <RunCommandCard name={name} />
      </div>
    </DemoGate>
  )
}

// ref: ebc09495dde3
