import { ApiError } from './apiError'

// Both codes mean the server has no disk room left.
const NODE_FULL_CODES = ['node_capacity_critical', 'low_disk']

export function isNodeFullError(error: unknown): boolean {
  return (
    error instanceof ApiError &&
    error.code !== undefined &&
    NODE_FULL_CODES.includes(error.code)
  )
}

// ref: 436613916142
