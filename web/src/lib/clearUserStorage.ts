// Browser state that belongs to one user. Keys not listed here (appearance,
// language, layout, dismissals) survive a sign out.
export const USER_CONTENT_PREFIXES: readonly string[] = [
  'draft:',
  'app-create-',
  'import-repo-draft',
  'repo-import-url',
  'env-draft:',
  'domain-policy-draft:',
  'levelrail.canvas.draft.v',
  'levelrail.addDomainWizard',
  'levelrail.credDraft.v1.',
  'lr.sqlConsole.tabs.',
  'explorer:last-table:',
  'exec-history:',
  'lr.dbWrite.',
  'levelrail.setupToken',
  'palette.recent',
  'palette.history',
  'palette.modeUse',
  'levelrail:recently-viewed',
  'levelrail.logs.recent',
  'apps.search.v1',
  'apps.savedViews.v1',
  'traffic.listSearch.',
  'settings-recent:v1',
  'shell.nav.recent',
  'lr.dnsSetup.domain.',
  'levelrail.restoreRun',
  'restart-tracker',
  'levelrail.fixReturnMarker',
  'levelrail.home.lastVisit',
  'levelrail.perf',
]

export function isUserContentKey(key: string): boolean {
  return USER_CONTENT_PREFIXES.some((p) => key.startsWith(p))
}

export function clearUserStorage(): void {
  for (const name of ['localStorage', 'sessionStorage'] as const) {
    try {
      const store = window[name]
      for (const key of Object.keys(store)) {
        if (isUserContentKey(key)) store.removeItem(key)
      }
    } catch {
      // Storage unavailable: nothing was saved there.
    }
  }
}

async function currentSubscription(): Promise<PushSubscription | null> {
  try {
    const registration =
      await navigator.serviceWorker?.getRegistration('/push-sw.js')
    return (await registration?.pushManager?.getSubscription()) ?? null
  } catch {
    return null
  }
}

/** The capability URL of this browser's push subscription, if it has one. */
export async function currentBrowserPushEndpoint(): Promise<string | null> {
  return (await currentSubscription())?.endpoint ?? null
}

/** Stops push to this browser; true when a subscription was removed. */
export async function unsubscribeBrowserPush(): Promise<boolean> {
  const subscription = await currentSubscription()
  return subscription
    ? await subscription.unsubscribe().catch(() => false)
    : false
}

// ref: a6c0bcf05e8b
