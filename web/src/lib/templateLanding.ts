import type { ComposeDeployResponse } from '../queries/compose'

// The service with a domain is the one an operator opens; support services have none.
export function landingService(result: ComposeDeployResponse) {
  return result.services.find((s) => s.domains?.length) ?? result.services[0]
}
