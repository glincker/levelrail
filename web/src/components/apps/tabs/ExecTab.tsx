import { useState } from 'react'
import { ReplicaPicker } from './ReplicaPicker'
import { LazyAppTerminal } from '../../LazyAppTerminal'
import { ExecPanel } from '../../ExecPanel'
import { RunCommandCard } from '../../RunCommandCard'
import { ExecAccessCard } from '../../ExecAccessCard'
import { useExecAccess } from '../../../queries/execAccess'
import { TerminalRecordings } from '../TerminalRecordings'
import { DemoGate } from '../../demo/DemoUnavailable'

// Shared by the classic exec route and the canvas sheet. The per-app opt-out
// is read once and passed down so the cards stay plain rendering.
export function ExecTab({
  name,
  initialReplica = 0,
}: {
  name: string
  initialReplica?: number
}) {
  const execAccess = useExecAccess(name)
  const enabled = execAccess.data.enabled
  const [replica, setReplica] = useState(initialReplica)

  return (
    <DemoGate reason="terminal">
      <div className="space-y-4">
        <ExecAccessCard appName={name} />
        {enabled ? (
          <ReplicaPicker name={name} value={replica} onChange={setReplica} />
        ) : null}
        {/* Keyed so a change never carries a session or output across replicas. */}
        <LazyAppTerminal
          key={`terminal-${replica}`}
          name={name}
          replica={replica}
          execEnabled={enabled}
        />
        <ExecPanel
          key={`exec-${replica}`}
          name={name}
          replica={replica}
          execEnabled={enabled}
        />
        <RunCommandCard name={name} />
        <TerminalRecordings name={name} />
      </div>
    </DemoGate>
  )
}

// ref: ebc09495dde3
