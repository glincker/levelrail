import type { ComposeDeployResponse } from '../queries/compose'

// The recorded login service wins, else the service with a domain is the one an operator opens; support services have none.
export function landingService(result: ComposeDeployResponse) {
  return (
    result.services.find((s) => s.name === result.setup?.service) ??
    result.services.find((s) => s.domains?.length) ??
    result.services[0]
  )
}
