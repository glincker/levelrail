// The access log carries no refusal reason, so point at every place that can refuse.
export function isRefused(status: number): boolean {
  return status === 403 || status === 429
}

// ref: 19a2b84d1ac8
