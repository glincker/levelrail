import { POLICY_KEYS } from '../components/storage/policyChips'
import { diskFloors, type DiskFloors } from '../lib/diskPressure'
import { useRuntimeSettings } from './runtimeSettings'

const KEYS = [
  POLICY_KEYS.lowFreeMb,
  POLICY_KEYS.criticalFreeMb,
  POLICY_KEYS.lowFreePercent,
  POLICY_KEYS.criticalFreePercent,
]

export function useDiskFloors(): DiskFloors {
  const { data } = useRuntimeSettings(KEYS)
  return diskFloors(data?.settings)
}
