import { afterEach, expect, it, vi } from 'vitest'
import { exportEnv, isStepUpRequired } from './envProtection'

afterEach(() => {
  vi.unstubAllGlobals()
})

it('asks for a step-up when the export masked a database for lack of one', async () => {
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(
      new Response('# DB_PASSWORD is masked\n', {
        headers: { 'X-Step-Up-Required': 'true' },
      }),
    )
    .mockResolvedValueOnce(new Response('DB_PASSWORD=fake-value\n'))
  vi.stubGlobal('fetch', fetchMock)

  const refused: unknown = await exportEnv('web', 'dotenv', true).catch(
    (error: unknown) => error,
  )
  expect(isStepUpRequired(refused)).toBe(true)
  await expect(exportEnv('web', 'dotenv', true)).resolves.toBe(
    'DB_PASSWORD=fake-value\n',
  )
})
