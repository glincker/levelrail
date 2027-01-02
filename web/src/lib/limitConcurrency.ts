/** Returns a runner that keeps at most max tasks in flight; an aborted waiting task never starts. */
export function createLimiter(max: number) {
  let active = 0
  const waiting: (() => void)[] = []
  return async <T>(
    task: () => Promise<T>,
    signal?: AbortSignal,
  ): Promise<T> => {
    if (active < max) active++
    else await new Promise<void>((resolve) => waiting.push(resolve))
    try {
      signal?.throwIfAborted()
      return await task()
    } finally {
      const next = waiting.shift()
      if (next) next()
      else active--
    }
  }
}

// ref: fca2caffaa8a
