import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import type { ReconcileCondition } from '../types/deploy'

// Shown when the host kernel cannot cap CPU time (internal/reconcile/cpu_limit.go).
export function CpuWeightNotice({
  conditions,
}: {
  conditions?: ReconcileCondition[]
}) {
  const { t } = useTranslation('appPages')
  const reasons = conditions?.map((c) => c.Reason)
  const key = reasons?.includes('CPULimitNotEnforced')
    ? 'resources.cpuNotEnforced'
    : reasons?.includes('CPUSharesOnly')
      ? 'resources.cpuWeightOnly'
      : null
  if (!key) return null
  return (
    <Alert className="mt-3">
      <AlertDescription>{t(key)}</AlertDescription>
    </Alert>
  )
}
