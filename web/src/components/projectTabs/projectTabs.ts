export const PROJECT_PANEL_TABS = ['logs', 'observability', 'settings'] as const
export type ProjectPanelTab = (typeof PROJECT_PANEL_TABS)[number]

// Only the Canvas shell tabs that have a panel; anything else (including
// architecture or a node sheet tab) keeps the project map.
export function projectPanelTab(
  tab: string | undefined,
): ProjectPanelTab | null {
  return PROJECT_PANEL_TABS.find((p) => p === tab) ?? null
}

// The app a panel shows: the picked one if it still belongs to the project.
export function pickPanelApp(names: string[], picked: string): string {
  return names.includes(picked) ? picked : (names[0] ?? '')
}

// ref: 140ae8545458
