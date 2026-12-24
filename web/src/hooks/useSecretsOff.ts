import { useSystemStatusOptional } from '../queries/systemStatus'

// True only when the server says it has no master key to store secrets with.
export function useSecretsOff(): boolean {
  return useSystemStatusOptional().data?.secrets_configured === false
}

// ref: bec7b8a18def
