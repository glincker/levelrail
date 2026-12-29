import { useMutation } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'

export interface EnvScanFinding {
  var: string
  rule_id: string
  description: string
  fingerprint: string
  allowed?: boolean
}

export async function scanEnvValues(
  appName: string,
  vars: Record<string, string>,
): Promise<EnvScanFinding[]> {
  const body = await apiRequest<{ findings: EnvScanFinding[] }>(
    `/api/v1/apps/${encodeURIComponent(appName)}/env/scan`,
    { method: 'POST', body: { vars }, fallbackMessage: 'scan env failed' },
  )
  return body.findings.filter((f) => !f.allowed)
}

export function useScanEnvValues(appName: string) {
  return useMutation({
    mutationFn: (vars: Record<string, string>) => scanEnvValues(appName, vars),
  })
}
