import { apiRequest } from '../lib/apiRequest'

export interface AgentReportRow {
  agent: string
  changes: number
  held: number
  refused: number
  failed: number
  undone: number
  targets: string[]
}

export interface AgentReport {
  days: number
  agents: AgentReportRow[]
  truncated: boolean
}

export async function fetchAgentReport(): Promise<AgentReport> {
  return apiRequest<AgentReport>('/api/v1/agent-report', {
    fallbackMessage: 'fetch agent report failed',
  })
}

// ref: 96fad2c05428
