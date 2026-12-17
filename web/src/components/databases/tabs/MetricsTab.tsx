import { DatabaseMonitoringPage } from '../monitoring/DatabaseMonitoringPage'

// The classic route adds its section links above this body; the sheet has its own tabs.
export function MetricsTab({ name }: { name: string }) {
  return <DatabaseMonitoringPage databaseName={name} />
}

// ref: b44d19f04017
