import { useQuery } from '@tanstack/react-query'
import {
  systemDoctorQueryOptions,
  type DoctorCheck,
} from '../../queries/systemDoctor'

export interface ServerAttention {
  /** Checks that failed; a warning can wait and does not count. */
  failed: readonly DoctorCheck[]
  /** The checks gave no answer, so nothing is known about the server. */
  unanswered: boolean
  checking: boolean
  needed: boolean
}

/** useServerAttention tells what keeps the server from being ready. */
export function useServerAttention(enabled: boolean): ServerAttention {
  const doctor = useQuery({
    ...systemDoctorQueryOptions(),
    enabled,
    retry: false,
  })
  const failed = (doctor.data?.checks ?? []).filter((c) => c.status === 'fail')
  const unanswered = doctor.isError
  return {
    failed,
    unanswered,
    checking: doctor.isLoading,
    needed: failed.length > 0 || unanswered,
  }
}

// ref: c2aa5993a873
