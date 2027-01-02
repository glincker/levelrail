import type { ReactElement } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import type { DatabaseResource } from '../types/databaseDetail'
import { DatabasePoolerCard } from './DatabasePoolerCard'
import { DatabaseParamsCard } from './databases/DatabaseParamsCard'
import { GitSourceSwitchPlan } from './GitSourceSwitchPlan'
import { ProbeStrip } from './health/ProbeStrip'
import { SelfHealCard } from './health/SelfHealCard'
import { PreviewPolicyCard } from './PreviewPolicyCard'
import { RestoreScheduleRow } from './projects/RestoreScheduleRow'
import { SyslogCard } from './settings/SyslogCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

function fail() {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
      ),
    ),
  )
}

const cases: [string, ReactElement][] = [
  ['self-heal', <SelfHealCard app="web" />],
  ['probe history', <ProbeStrip app="web" />],
  [
    'pooler',
    <DatabasePoolerCard database={{ name: 'pg' } as DatabaseResource} />,
  ],
  ['database parameters', <DatabaseParamsCard database="pg" />],
  [
    'switch plan',
    <GitSourceSwitchPlan
      appName="web"
      repoUrl="https://example.com/a.git"
      branch="main"
      onApply={() => undefined}
    />,
  ],
  ['restore schedule', <RestoreScheduleRow projectId="p1" />],
  ['preview policy', <PreviewPolicyCard appName="web" />],
  ['system log', <SyslogCard />],
]

describe('failed reads stay visible', () => {
  it.each(cases)('%s offers a retry after a 500', async (_name, element) => {
    fail()
    renderWithQueryI18n(element)
    const retry = await screen.findByRole('button', { name: 'Retry' })
    await userEvent.setup().click(retry)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
