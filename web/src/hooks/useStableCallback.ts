import { useCallback, useLayoutEffect, useRef } from 'react'

/** A function with a fixed identity that always calls the latest closure, so memo children keep their props. */
export function useStableCallback<A extends unknown[], R>(
  fn: (...args: A) => R,
): (...args: A) => R {
  const ref = useRef(fn)
  useLayoutEffect(() => {
    ref.current = fn
  })
  return useCallback((...args: A) => ref.current(...args), [])
}

// ref: 15f320d9d6f1
