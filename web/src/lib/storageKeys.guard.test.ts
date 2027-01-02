/// <reference types="vite/client" />
import { describe, expect, it } from 'vitest'
import { isUserContentKey } from './clearUserStorage'

// A new storage key goes here (survives sign out) or in USER_CONTENT_PREFIXES.
const PREFERENCE_KEYS = new Set([
  'adopt.choices.v1',
  'app-auth-username',
  'app-last-username',
  'app-power:skip-restart-confirm',
  'app.recommended.dismissed.',
  'app.tabs.showAll',
  'levelrail.remember.off',
  'apps.groupBy.v1',
  'apps.sortBy.v1',
  'apps.viewMode.v1',
  'avatar-recipe:',
  'avatar-style:',
  'bringExisting.dismissed.v1',
  'build-strain-suggestion-dismissed',
  'dashboard-2fa-nudge-until:',
  'dashboard-alerting-quick-setup-dismissed',
  'dashboard.apps.view',
  'dashboard.layout.v1',
  'dashboard.nameprompt.v1',
  'dashboard.present.v1',
  'dashboard.restoreDue.dismissed.v1',
  'dashboard.tab.v1',
  'dashboard.tabs.v1',
  'demo.tour.dismissed.v1',
  'dock.state.v2',
  'docker-problem-open',
  'environment.scope.v1',
  'fixit-auto:',
  'get-started-bubble:hidden:',
  'gitAccountFilter.v1',
  'glinr-disclosure:',
  'infra-canvas:',
  'launch-success-dismissed:',
  'launch.layout.v1',
  'levelrail-addon-language',
  'levelrail-appearance-sync',
  'levelrail-appearance-v1',
  'levelrail-canvas-fullscreen',
  'levelrail-canvas-groups-collapsed',
  'levelrail-canvas-layers',
  'levelrail-canvas-map-mode',
  'levelrail-canvas-popped',
  'levelrail-canvas-usage-layer',
  'levelrail-landing-applied',
  'levelrail-language-chosen',
  'levelrail-shell-mode',
  'levelrail-shell-offer-seen',
  'levelrail-theme',
  'levelrail-view-mode',
  'levelrail.banners.dismissed.v1',
  'levelrail.canvas.sheetWidth',
  'levelrail.canvas.view',
  'levelrail.cloudflare.dns.zone',
  'levelrail.cloudflare.zone.',
  'levelrail.credDraft.choice.v1',
  'levelrail.databases.cards',
  'levelrail.deploySuggestions.dismissed.v1.',
  'levelrail.effects',
  'levelrail.iacStudio.view',
  'levelrail.lastChoice.',
  'levelrail.logs.wrap',
  'levelrail.mail.tab',
  'levelrail.onboarding.',
  'levelrail.projects.pins',
  'levelrail.projects.sort',
  'levelrail.projects.wallLayout',
  'levelrail.recovery.nudge.snoozedUntil.v1',
  'levelrail.run.section.',
  'levelrail.sample-project',
  'levelrail.settings.pins.',
  'levelrail.sheet.widths',
  'levelrail.status.advisoryOpen',
  'levelrail.table.',
  'levelrail.zoneDrain',
  'levelrail:last-deploy-target',
  'levelrail:offline-notice-dismissed',
  'levelrail:palette-bubbles',
  'levelrail:pinned-pages',
  'lr-next-step-dismissed:',
  'lr.afterInstall.dismissed.',
  'lr.cloudProvider.account.',
  'lr.cloudflare.dnsNudgeDismissed',
  'lr.cloudflare.source',
  'lr.dashCertOffer.',
  'lr.fold.createApp',
  'lr.fold.gitBuild',
  'lr.fold.gitNetwork',
  'lr.lastBackupTarget',
  'lr.moreOptions.open.',
  'lr.nextSteps.dismissed',
  'lr.orgSwitcher.v1',
  'lr.wiring.app.',
  'lr.wiring.pages.',
  'lr:install-card-dismissed',
  'migration-acks-',
  'overview.dismissed.',
  'overview.setup.dismissed.',
  'palette.position',
  'project.scope.v1',
  'project.viewed.v1',
  'settings-sidebar-pins:v1',
  'shell.issues.snoozed',
  'shell.layout.owner',
  'shell.mode.auto',
  'shell.mode.autoUndone',
  'shell.mode.dismissed',
  'shell.mode.effective',
  'shell.mode.legacyDismissed',
  'shell.mode.user',
  'shell.nav.app.open',
  'shell.nav.global.open',
  'shell.nav.global.pins',
  'shell.nav.global.prefs',
  'shell.nav.projectsTree.open',
  'shell.notifications.read',
  'shell.whatsnew.lastSeenVersion',
  'shell.whatsnew.toastedVersion',
  'sidebar_state',
  'slo-suggestion-dismissed:',
  'ssh-installs-dismissed',
  'sso-auto-redirect-at',
  'stale-chunk-reload',
  'templates.density',
  'templates.strip.',
  'ui-density',
  'ui-page-width',
  'update-strip:dismissed',
  'upgrade-seen:',
  'upgrade-tracker',
])

// Generic helpers and keys built elsewhere; their real keys are listed above.
const PASS_THROUGH = new Set([
  'components/SettingsScopedSidebar.tsx|LAYOUT_KEYS.settingsPins',
  'lib/clearUserStorage.ts|key',
  'components/cloudflareHub/zonePicker/useZoneSelection.ts|key',
  'components/overview/useDismissed.ts|key',
  'components/pages/wiringKit.tsx|key',
  'components/schedules/JobsBulkToggleDialog.tsx|key',
  'components/shell/persist.ts|key',
  'components/shell/useNavPrefs.ts|key',
  'components/shell/usePersistedToggles.ts|key',
  'hooks/useDashboardLayout.ts|LAYOUT_KEYS.cards',
  'hooks/useDashboardTabs.ts|key',
  'hooks/useDraft.ts|string',
  'hooks/useDraft.ts|k',
  'hooks/useFormDraft.ts|string',
  'hooks/useFormDraft.ts|baseKey',
  'hooks/useFormDraft.ts|storageKey',
  'hooks/useInfraCanvas.ts|cacheKey(projectId, phone)',
  'hooks/usePersistedFlag.ts|key',
  'hooks/usePinnedPages.ts|KEY',
  'lib/credentialDraft.ts|k',
  'lib/onboardingRun.ts|scoped(key)',
  'lib/usage/layoutDoc.ts|LAYOUT_KEYS.nav',
  'lib/usage/layoutDoc.ts|LAYOUT_KEYS.navPins',
  'lib/usage/layoutDoc.ts|LAYOUT_KEYS.settingsPins',
  'lib/usage/layoutDoc.ts|LAYOUT_KEYS.pages',
  'lib/usage/layoutDoc.ts|LAYOUT_KEYS.cards',
  'lib/usage/layoutDoc.ts|key',
  'lib/usage/localStore.ts|key',
])

const sources = Object.fromEntries(
  Object.entries(
    import.meta.glob<string>(['../**/*.{ts,tsx}', './**/*.{ts,tsx}'], {
      query: '?raw',
      import: 'default',
      eager: true,
    }),
  )
    .map(([path, text]): [string, string] => [
      path.startsWith('./') ? `lib/${path.slice(2)}` : path.slice(3),
      text,
    ])
    .filter(
      ([path]) =>
        !path.includes('.test.') && !/^(test|dev|locales|queries)\//.test(path),
    ),
)

const CALL =
  /(?:(?:\.(?:getItem|setItem|removeItem)|\b(?:usePersistedFlag|usePersistedToggles|useStoredRaw|readRaw|writeRaw|readJson|writeJson)(?:<\w+>)?)\(|\bstorageKey[:=]\{?)\s*(`[^`\n]*`|'[^'\n]*'|"[^"\n]*"|[\w.]+(?:\([^()\n]*\))?(?:\s*\+\s*\w+)?)/g

function definition(name: string, isCall: boolean, text: string) {
  const pattern = isCall
    ? `(?:const ${name}\\s*=\\s*\\([^)]*\\)(?::\\s*string)?\\s*=>|function ${name}\\([^)]*\\)[^{]*\\{\\s*return)\\s*([^\\n]+)`
    : `const ${name}(?::\\s*string)?\\s*=\\s*([^\\n]+)`
  return new RegExp(pattern).exec(text)?.[1]?.trim()
}

// The static head of a key expression, following constants and key builders.
function resolveKey(expr: string, own: string, depth = 0): string | null {
  if (depth > 4) return null
  const literal = /^['"`]([^'"`$]+)/.exec(expr)
  if (literal) return literal[1] ?? null
  const value =
    /^`\$\{(\w+)\}/.exec(expr) ??
    /^([A-Za-z_]\w*)(?=$|\s*\+|\s*as\b)/.exec(expr)
  const match = value ?? /^([A-Za-z_]\w*)\(/.exec(expr)
  const name = match?.[1]
  if (!name) return null
  const local = definition(name, !value, own)
  if (local) return resolveKey(local, own, depth + 1)
  const exported = new RegExp(`export (?:const|function) ${name}\\b`)
  for (const text of Object.values(sources)) {
    const rhs = exported.test(text) ? definition(name, !value, text) : undefined
    if (rhs) return resolveKey(rhs, text, depth + 1)
  }
  return null
}

describe('browser storage keys', () => {
  it('are each classified as preference or user content', () => {
    const unclassified = new Set<string>()
    let seen = 0
    for (const [path, text] of Object.entries(sources)) {
      for (const [, expr = ''] of text.matchAll(CALL)) {
        seen += 1
        if (PASS_THROUGH.has(`${path}|${expr}`)) continue
        const key = resolveKey(expr, text)
        if (key && (isUserContentKey(key) || PREFERENCE_KEYS.has(key))) continue
        unclassified.add(`${path}|${key ?? expr}`)
      }
    }
    expect(seen).toBeGreaterThan(PREFERENCE_KEYS.size)
    expect([...unclassified]).toEqual([])
  })

  it('never lists a preference as user content', () => {
    expect([...PREFERENCE_KEYS].filter(isUserContentKey)).toEqual([])
  })
})
