// Minimal service worker for browser push notifications and the offline
// notice. Registered by BrowserPushField.tsx and, for the installed app, by
// lib/pwaInstall.ts. It caches nothing: page loads go to the network, and only
// a failed one is answered with a short offline page.

self.addEventListener('install', () => {
  // Activate immediately: there is no previous version of this worker
  // to keep serving old content for, unlike a caching service worker.
  self.skipWaiting()
})

self.addEventListener('activate', (event) => {
  event.waitUntil(self.clients.claim())
})

// The app's translations are unreachable offline, so the notice carries its own.
const offlineText = {
  de: [
    'Du bist offline',
    'Der Server ist nicht erreichbar.',
    'Erneut versuchen',
  ],
  en: ['You are offline', 'The server cannot be reached.', 'Try again'],
  es: ['Sin conexión', 'No se puede acceder al servidor.', 'Reintentar'],
  fr: ['Vous êtes hors ligne', 'Le serveur est injoignable.', 'Réessayer'],
  ja: ['オフラインです', 'サーバーに接続できません。', '再試行'],
  pt: [
    'Você está offline',
    'Não foi possível acessar o servidor.',
    'Tentar novamente',
  ],
  ru: ['Нет подключения', 'Сервер недоступен.', 'Повторить'],
  zh: ['您已离线', '无法连接到服务器。', '重试'],
}

function offlinePage() {
  const wanted = String(self.navigator?.language ?? '').slice(0, 2)
  const lang = Object.hasOwn(offlineText, wanted) ? wanted : 'en'
  const [title, body, retry] = offlineText[lang]
  return new Response(
    `<!doctype html><html lang="${lang}"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark"><title>${title}</title><h1>${title}</h1><p>${body}</p><p><a href="">${retry}</a></p></html>`,
    { status: 503, headers: { 'Content-Type': 'text/html; charset=utf-8' } },
  )
}

// Only page loads: API replies and assets are never handled here.
self.addEventListener('fetch', (event) => {
  if (event.request.mode !== 'navigate') return
  if (new URL(event.request.url).pathname.startsWith('/api/')) return
  event.respondWith(fetch(event.request).catch(offlinePage))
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
