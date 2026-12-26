import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { TemplateHardwareNotice } from './TemplateHardwareNotice'

const gpus = [
  { node_id: '', name: 'local', is_local: true, present: false, gpu_count: 0 },
  {
    node_id: 'n2',
    name: 'rig',
    present: true,
    gpu_count: 1,
    schedulable: true,
  },
]

describe('TemplateHardwareNotice', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('offers a server that has a GPU', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          new Response(
            JSON.stringify(
              url.includes('/gpus')
                ? gpus
                : { requirements: { findings: [{ code: 'devices' }] } },
            ),
          ),
        ),
      ),
    )
    const onNode = vi.fn()
    await renderInRouter(
      <TemplateHardwareNotice templateId="x" node="" onNode={onNode} />,
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Use rig' }),
    )
    expect(onNode).toHaveBeenCalledWith('n2')
    expect(screen.getByRole('link', { name: 'Open Nodes' })).toBeInTheDocument()
  })
})
