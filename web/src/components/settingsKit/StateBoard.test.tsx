import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { StateBoard, type StateItem } from './StateBoard'

const item = (id: string, tone: StateItem['tone']): StateItem => ({
  id,
  group: 'a',
  title: id,
  state: `${id} state`,
  tone,
  action: `Edit ${id}`,
  dialog: { body: <p>{`${id} body`}</p> },
})

function renderBoard(url: string) {
  const root = createRootRoute({
    component: () => (
      <StateBoard
        items={[item('fine', 'ok'), item('broken', 'warn')]}
        groups={[{ id: 'a', title: 'Account' }]}
      />
    ),
  })
  const router = createRouter({
    routeTree: root,
    history: createMemoryHistory({ initialEntries: [url] }),
  })
  renderWithQueryI18n(<RouterProvider router={router} />)
  return router
}

it('lists rows that need attention first and opens a row from its action', async () => {
  const router = renderBoard('/')
  await screen.findByText('broken state')
  expect(
    screen.getAllByRole('heading', { level: 3 }).map((h) => h.textContent),
  ).toEqual(['broken', 'fine'])
  await userEvent.click(screen.getByRole('button', { name: 'Edit fine' }))
  expect(await screen.findByRole('dialog')).toHaveTextContent('fine body')
  expect(router.state.location.hash).toBe('fine')
})

it('opens the dialog named by the URL hash', async () => {
  renderBoard('/#broken')
  expect(await screen.findByRole('dialog')).toHaveTextContent('broken body')
})
