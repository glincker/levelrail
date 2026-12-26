import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, vi } from 'vitest'

/** Stubs fetch so a GET returns get(url) and any other method succeeds. */
export function stubApi(get: (url: string) => unknown) {
  const mock = vi.fn((url: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        JSON.stringify((init?.method ?? 'GET') === 'GET' ? get(url) : {}),
      ),
    ),
  )
  vi.stubGlobal('fetch', mock)
  return mock
}

/** Clicks trigger, proves nothing was sent (also after Cancel), then confirms. */
export async function expectCallOnlyAfterConfirm(
  trigger: HTMLElement,
  confirmName: string,
  calls: () => string[],
  expected: string,
) {
  await userEvent.click(trigger)
  await userEvent.click(
    within(await screen.findByRole('dialog')).getByRole('button', {
      name: 'Cancel',
    }),
  )
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).toBeNull()
  })
  expect(calls()).toEqual([])

  await userEvent.click(trigger)
  const dialog = await screen.findByRole('dialog')
  expect(calls()).toEqual([])
  await userEvent.click(
    within(dialog).getByRole('button', { name: confirmName }),
  )
  await waitFor(() => {
    expect(calls()).toEqual([expected])
  })
}

/** Every non-GET request a stubbed fetch saw, as "METHOD url". */
export function writes(mock: ReturnType<typeof stubApi>) {
  return () =>
    mock.mock.calls
      .filter(([, init]) => (init?.method ?? 'GET') !== 'GET')
      .map(([url, init]) => `${init?.method ?? ''} ${url}`)
}
