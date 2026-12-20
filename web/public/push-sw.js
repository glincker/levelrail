// Minimal service worker for browser push notifications. Registered by
// BrowserPushField.tsx, scoped to "/" only to receive push events and
// show a Notification; it does not cache anything or intercept fetch,
// so it never interferes with the dashboard's own normal loading.

self.addEventListener('install', () => {
  // Activate immediately: there is no previous version of this worker
  // to keep serving old content for, unlike a caching service worker.
  self.skipWaiting()
})

self.addEventListener('activate', (event) => {
  event.waitUntil(self.clients.claim())
})

const defaultTag = 'levelrail-notification'

// safeTarget returns a same origin URL for a relative path, else null.
function safeTarget(path) {
  if (typeof path !== 'string' || !path.startsWith('/')) {
    return null
  }
  // The URL parser reads backslashes as slashes and drops tabs and newlines.
  if (path.startsWith('//') || /[\\\u0000-\u001f\u007f]/.test(path)) {
    return null
  }
  const url = new URL(path, self.location.origin)
  return url.origin === self.location.origin ? url.href : null
}

self.addEventListener('push', (event) => {
  let payload = { title: 'Levelrail', body: '' }
  try {
    if (event.data) {
      payload = event.data.json()
    }
  } catch {
    // A push with no JSON body (or a malformed one) still shows a
    // generic notification rather than silently dropping the event.
  }

  const tagged = typeof payload.tag === 'string' && payload.tag !== ''

  // The action only opens the app; the signed in user confirms the write there.
  const ackUrl = safeTarget(payload.ackUrl) ? payload.ackUrl : undefined

  const approveUrl = safeTarget(payload.approveUrl)
    ? payload.approveUrl
    : undefined
  const rejectUrl = safeTarget(payload.rejectUrl)
    ? payload.rejectUrl
    : undefined
  const actions = []
  if (ackUrl) actions.push({ action: 'ack', title: 'Acknowledge' })
  if (approveUrl) actions.push({ action: 'approve', title: 'Approve' })
  if (rejectUrl) actions.push({ action: 'reject', title: 'Reject' })

  event.waitUntil(
    self.registration.showNotification(payload.title || 'Levelrail', {
      body: payload.body || '',
      icon: '/apple-touch-icon.png',
      badge: '/apple-touch-icon.png',
      tag: tagged ? payload.tag : defaultTag,
      // A replaced notification is otherwise silent.
      renotify: true,
      data: { url: payload.url, ackUrl, approveUrl, rejectUrl },
      actions,
    }),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const data = event.notification.data
  const byAction = {
    ack: data?.ackUrl,
    approve: data?.approveUrl,
    reject: data?.rejectUrl,
  }
  const target = safeTarget(byAction[event.action] ?? data?.url)
  event.waitUntil(
    self.clients
      .matchAll({ type: 'window', includeUncontrolled: true })
      .then((windows) => {
        // With a target, only a window already on it is reused, so no open form is navigated away.
        const match = windows.find(
          (client) => 'focus' in client && (!target || client.url === target),
        )
        if (match) {
          return match.focus()
        }
        if (self.clients.openWindow) {
          return self.clients.openWindow(target ?? '/')
        }
        return undefined
      }),
  )
})
