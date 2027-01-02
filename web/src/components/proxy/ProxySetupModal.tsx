// One tailored setup flow per provider type. The provider was chosen on the
// page, so no flow asks for it again.
import { BuiltInFlow } from './BuiltInFlow'
import type { FlowProps } from './flowTypes'
import { ManagedFlow } from './ManagedFlow'
import { ManualFlow } from './ManualFlow'
import { FALLBACK_PROVIDERS } from './proxyProviders'

export default function ProxySetupModal(props: FlowProps) {
  const providers = props.data.providers ?? FALLBACK_PROVIDERS
  const mode = providers.find((p) => p.kind === props.kind)?.mode
  if (mode === 'managed') return <ManagedFlow {...props} />
  if (mode === 'manual') return <ManualFlow {...props} />
  return <BuiltInFlow {...props} />
}

// ref: 4cfba7ab5642
