import type { Mutation, MutationCache } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import { ApiError, isUnauthorized } from './apiError'
import { getDemoInfo } from './demoStore'
import { errorText } from './errorText'
import { claimErrorToast, queueDefaultToast } from './errorToastSignal'
import { translateShared } from './activeLocale'

// Default failure toast for mutations that handle no error themselves.
// A caller opts out with meta: { errorToast: false } (e.g. it renders ApiErrorAlert).
export function toastMutationError(
  error: unknown,
  mutation: Mutation<unknown, unknown, unknown, unknown>,
  cache?: MutationCache,
): void {
  if (mutation.options.onError || mutation.meta?.errorToast === false) return
  // 401 redirects to login instead.
  if (isUnauthorized(error)) return
  // The demo shows its own single read-only notice for blocked writes.
  if (
    getDemoInfo().enabled &&
    error instanceof ApiError &&
    error.status === 403
  )
    return
  const show = () => {
    const { title, message, action } = errorText(error)
    toast.add({
      title:
        title ?? translateShared('apiError.toastTitle', 'That did not work'),
      description: action ? `${message} ${action}` : message,
      type: 'error',
    })
  }
  if (!cache) return show()
  // A handler passed to mutate() is not in mutation.options. It runs while the
  // error is dispatched, just before this event, so a toast from it shows up here.
  const unsubscribe = cache.subscribe((event) => {
    if (
      event.type !== 'updated' ||
      event.mutation !== mutation ||
      event.action.type !== 'error'
    ) {
      return
    }
    unsubscribe()
    if (!claimErrorToast()) queueDefaultToast(show)
  })
}
