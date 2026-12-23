import { ApiError } from '../../lib/apiError'

// 501 means no master key; every other refusal already reads well as sent.
export function tailscaleErrorText(error: Error, noMasterKey: string): string {
  return error instanceof ApiError && error.status === 501
    ? noMasterKey
    : error.message
}
