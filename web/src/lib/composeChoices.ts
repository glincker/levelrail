import type { PortChoice } from '../types/composeChoices'

export function portKey(
  choice: Pick<PortChoice, 'service' | 'container_port' | 'protocol'>,
) {
  return `${choice.service}:${choice.container_port}/${choice.protocol || 'tcp'}`
}

// One choice per port: the newest answer replaces the earlier one.
export function upsertChoice(choices: PortChoice[], next: PortChoice) {
  const key = portKey(next)
  return [...choices.filter((c) => portKey(c) !== key), next]
}

// ref: e81e80416fdc
