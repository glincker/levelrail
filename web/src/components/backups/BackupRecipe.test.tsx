import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import type { BackupRecipe } from '../../types/backupProtection'
import { withRecipe } from './backupRecipe'
import { ProtectPlanDialog } from './ProtectPlanDialog'
import { VolumePolicyDialog } from './VolumePolicyDialog'

const recipe: BackupRecipe = {
  template_id: 'nextcloud',
  template_name: 'Nextcloud',
  state: 'available',
  excludes: [{ path: 'previews', kind: 'thumbnails' }],
  pre_hook: 'occ on',
  post_hook: 'occ off',
  pause: false,
  after_restore: null,
  fingerprint: 'abc123',
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('keeps typed hooks as a pair and adds only missing paths', () => {
  const draft = {
    excludes: ['mine', 'previews'],
    preHook: '',
    postHook: 'my command',
    pause: true,
  }
  expect(withRecipe(draft, recipe)).toEqual(draft)
})

function stubFetch(body: (url: string, init?: RequestInit) => unknown) {
  const mock = vi.fn((url: string, init?: RequestInit) =>
    Promise.resolve(new Response(JSON.stringify(body(url, init)))),
  )
  vi.stubGlobal('fetch', mock)
  return () =>
    mock.mock.calls
      // The retention preview is a POST that saves nothing.
      .filter(([url]) => !url.endsWith('/preview'))
      .filter(([, init]) => init?.method === 'PUT' || init?.method === 'POST')
      .map(([, init]) => JSON.parse(init?.body as string) as unknown)
}

const policy = {
  service_name: 'cloud',
  volume_name: 'data',
  retain_daily: 0,
  retain_weekly: 0,
  retain_monthly: 0,
  pre_hook: '',
  post_hook: '',
  quiesce: '',
  excludes: ['mine'],
  // The same stub answers the retention preview.
  items: [],
  delete_count: 0,
  freed_bytes: 0,
}

function openPolicy(state: BackupRecipe['state']) {
  const sent = stubFetch(() => ({ ...policy, recipe: { ...recipe, state } }))
  renderWithQueryI18n(
    <VolumePolicyDialog
      app="cloud"
      volume="data"
      open
      onOpenChange={() => undefined}
    />,
  )
  return sent
}

it('fills the policy form and saves nothing until the operator does', async () => {
  const sent = openPolicy('available')
  expect(await screen.findByText('occ on')).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Use recipe' }))
  expect(screen.getByLabelText('Command before backup')).toHaveValue('occ on')
  expect(sent()).toHaveLength(0)
  await userEvent.click(screen.getByRole('button', { name: 'Save policy' }))
  expect(sent()).toEqual([
    expect.objectContaining({
      pre_hook: 'occ on',
      post_hook: 'occ off',
      excludes: ['mine', 'previews'],
    }),
  ])
})

it('does not let a caller without access use the recipe', async () => {
  openPolicy('no_access')
  expect(
    await screen.findByRole('button', { name: 'Use recipe' }),
  ).toBeDisabled()
  expect(screen.getByText(/needs the write:sensitive/)).toBeInTheDocument()
})

it('applies a planned recipe only when it is ticked', async () => {
  const item = {
    action: 'schedule',
    kind: 'volume',
    app_name: 'cloud',
    name: 'data',
  }
  const sent = stubFetch((url, init) =>
    url.includes('coverage')
      ? { resources: [], targets: [] }
      : init?.method === 'POST'
        ? {
            applied: true,
            gaps: [],
            items: [{ ...item, status: 'created', recipe_status: 'created' }],
          }
        : {
            applied: false,
            gaps: [],
            items: [{ ...item, status: 'planned', recipe }],
          },
  )
  renderWithQueryI18n(<ProtectPlanDialog onClose={() => undefined} />)
  const box = await screen.findByRole('checkbox', {
    name: 'Apply the Nextcloud backup recipe',
  })
  expect(box).not.toBeChecked()
  expect(screen.getByText('occ off')).toBeInTheDocument()
  await userEvent.click(box)
  await userEvent.click(screen.getByRole('button', { name: 'Apply plan' }))
  expect(await screen.findByText('Backup recipe: Done.')).toBeInTheDocument()
  expect(sent()).toEqual([
    { recipes: [{ app_name: 'cloud', name: 'data', fingerprint: 'abc123' }] },
  ])
})
