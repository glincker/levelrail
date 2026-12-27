// Read only the outcome. A successful challenge can still require another step.
export function sceneState(result: {
  isPending: boolean
  isError: boolean
  data?: unknown
}) {
  if (result.isPending) return 'verifying'
  if (result.isError) return 'error'
  const data = result.data
  if (
    data &&
    typeof data === 'object' &&
    'username' in data &&
    typeof data.username === 'string' &&
    data.username &&
    !('approval_required' in data) &&
    !('mfa_required' in data)
  )
    return 'success'
  return undefined
}

// ref: f880c7507adc
