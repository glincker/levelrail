import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { hostFirewallKeys } from '../../queries/hostFirewall'
import { systemDoctorKeys } from '../../queries/systemDoctor'

/** Re-reads both the preflight check and the host firewall. */
export function useRecheckFirewall() {
  const queryClient = useQueryClient()
  const [pending, setPending] = useState(false)
  function recheck() {
    setPending(true)
    void Promise.all(
      [systemDoctorKeys.all, hostFirewallKeys.all].map((queryKey) =>
        queryClient.invalidateQueries({ queryKey }),
      ),
    ).finally(() => setPending(false))
  }
  return { recheck, pending }
}
