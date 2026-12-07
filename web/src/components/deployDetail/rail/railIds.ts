import type { RailStageId } from '../../../lib/deployRail'

export type RailSelection = RailStageId | 'raw'

export const railTabId = (id: RailSelection) => `deploy-rail-tab-${id}`

export const RAIL_PANEL_ID = 'deploy-rail-panel'

// ref: 3a3599e3cb31
