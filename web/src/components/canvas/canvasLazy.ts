import { lazy } from 'react'

// The servers view and the dialogs load on first use, to keep the canvas chunk in budget.
export const ServerZones = lazy(() =>
  import('./zones/ServerZones').then((m) => ({ default: m.ServerZones })),
)
export const CanvasOverview = lazy(() =>
  import('./overview/CanvasOverview').then((m) => ({
    default: m.CanvasOverview,
  })),
)
export const AddAppDialog = lazy(() =>
  import('./CanvasForms').then((m) => ({ default: m.AddAppDialog })),
)
export const AddDatabaseDialog = lazy(() =>
  import('./CanvasForms').then((m) => ({ default: m.AddDatabaseDialog })),
)
export const CanvasConnectConfirm = lazy(() =>
  import('./CanvasFlowConfirm').then((m) => ({
    default: m.CanvasConnectConfirm,
  })),
)
export const CanvasDomainConfirm = lazy(() =>
  import('./CanvasFlowConfirm').then((m) => ({
    default: m.CanvasDomainConfirm,
  })),
)
export const CanvasComposeDialog = lazy(() =>
  import('./CanvasCompose').then((m) => ({ default: m.CanvasComposeDialog })),
)
export const CanvasComposeReview = lazy(() =>
  import('./CanvasCompose').then((m) => ({ default: m.CanvasComposeReview })),
)
export const CanvasTemplateDialog = lazy(() =>
  import('./CanvasTemplate').then((m) => ({ default: m.CanvasTemplateDialog })),
)
export const CanvasTemplateReview = lazy(() =>
  import('./CanvasTemplate').then((m) => ({ default: m.CanvasTemplateReview })),
)

// ref: 3858d7feafa7
