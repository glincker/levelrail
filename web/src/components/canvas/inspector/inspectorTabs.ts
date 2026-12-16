import { canvasSelection, type ViewContext } from '../../../lib/viewContext'

// Slugs match the dashboard app tab slugs and the parity registry ids.
export const INSPECTOR_TABS = [
  'overview',
  'logs',
  'deploys',
  'environment',
  'metrics',
  'deploy-settings',
  'domains',
] as const
export type InspectorTab = (typeof INSPECTOR_TABS)[number]

export function isInspectorTab(
  value: string | undefined,
): value is InspectorTab {
  return INSPECTOR_TABS.some((t) => t === value)
}

// ?tab= from the shared view context opens that tab when it has an inspector body.
export function inspectorTabFromContext(ctx: ViewContext): InspectorTab | null {
  const tab = canvasSelection(ctx)?.tab
  return isInspectorTab(tab) ? tab : null
}

// ref: be3cc8657750
