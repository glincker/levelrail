import type {
  ProxyIntegration,
  ProxyProviderKind,
} from '../../queries/proxyIntegration'

export interface FlowProps {
  open: boolean
  kind: ProxyProviderKind
  data: ProxyIntegration
  checking: boolean
  refetch: () => unknown
  restartPolling: () => void
  onClose: () => void
  onSwitchBack: () => void
  onAddDomain: () => void
}

// ref: af2281f93932
