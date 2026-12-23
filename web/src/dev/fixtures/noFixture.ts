// DEV only: marks a path no fixture covers, since undefined is not a body either.
export const NO_FIXTURE = Symbol('no-fixture')

export type AreaRead = (
  data: import('./scenarios').ScenarioData,
  url: URL,
) => unknown
