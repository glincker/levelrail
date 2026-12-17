import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/canvas.json'
import { draftStorageKey, saveDraft } from '../../lib/canvasDraftStorage'
import { CanvasPage } from './CanvasPage'

const live = {
  nodes: [{ id: 'database:main', kind: 'database' as const, label: 'main' }],
  edges: [],
}

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
  useNavigate: () => vi.fn(),
  useSearch: () => ({}),
}))
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('../../hooks/useViewMode', () => ({
  useShellMode: () => ({ mode: 'classic', available: false, setMode: vi.fn() }),
}))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
}))
vi.mock('../Breadcrumbs', () => ({ Breadcrumbs: () => null }))
vi.mock('../viewMode/ViewModeSwitch', () => ({ ViewModeSwitch: () => null }))
vi.mock('../viewMode/ProjectViewActions', () => ({
  ProjectViewActions: () => null,
}))
vi.mock('../topology/InfraCanvas', () => ({
  InfraCanvas: () => null,
  PALETTE_MIME: 'application/x-test',
}))
vi.mock('@/hooks/use-mobile', () => ({ useIsMobile: () => false }))
vi.mock('../../hooks/useExperimental', () => ({
  useExperimentalFeatures: () => ['iac'],
}))
vi.mock('../../hooks/useCanvasReview', () => ({
  useCanvasReview: () => ({
    open: false,
    review: vi.fn(),
    close: vi.fn(),
    stepUp: { scope: null, onVerified: vi.fn(), cancel: vi.fn() },
  }),
}))
vi.mock('@/queries/databases', () => ({
  useDatabases: () => ({ data: [] }),
}))
vi.mock('../../queries/projects', () => ({
  useProject: () => ({ data: { name: 'demo' } }),
}))
vi.mock('../../queries/projectTopology', () => ({
  useLiveProjectTopology: () => ({ data: live }),
}))
vi.mock('../../queries/canvasDraft', () => ({
  useCanvasDraft: () => ({ isSuccess: false, data: undefined }),
  useSaveCanvasDraft: () => ({ mutate: vi.fn() }),
}))
vi.mock('../env/StepUpDialog', () => ({ StepUpDialog: () => null }))
vi.mock('./CanvasReviewDialog', () => ({ CanvasReviewDialog: () => null }))
vi.mock('./CanvasForms', () => ({
  AddAppDialog: () => null,
  AddDatabaseDialog: () => null,
  ConnectForm: () => null,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['canvas'],
  defaultNS: 'canvas',
  resources: { en: { canvas: en } },
  interpolation: { escapeValue: false },
})

beforeEach(() => window.localStorage.clear())

describe('CanvasPage draft restore', () => {
  it('restores a stored draft, prunes dead apps, and Discard clears it', async () => {
    saveDraft('p1', {
      placements: {},
      ops: [
        { id: 'op-1', type: 'add-app', name: 'web', image: 'nginx', port: 80 },
        {
          id: 'op-2',
          type: 'connect',
          app: 'ghost',
          database: 'main',
          envVar: '',
        },
      ],
    })
    render(
      <I18nextProvider i18n={i18n}>
        <CanvasPage projectId="p1" />
      </I18nextProvider>,
    )
    expect(screen.getByText('1 pending change')).toBeTruthy()
    expect(screen.getByText('Restored your unsaved draft')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Discard draft' }))
    expect(screen.queryByText('Restored your unsaved draft')).toBeNull()
    expect(window.localStorage.getItem(draftStorageKey('p1'))).toBeNull()
  })
})
