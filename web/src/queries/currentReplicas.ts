import type { AppContainer } from '../types/appContainers'

/** Running replicas of the current release; a held previous one counts only while nothing newer runs. */
export function currentRunning(containers: AppContainer[]): AppContainer[] {
  const running = containers.filter((c) => c.state === 'running')
  const current = running.filter((c) => !c.previous)
  return current.length > 0 ? current : running
}

// ref: 23ec5cfbb6bb
