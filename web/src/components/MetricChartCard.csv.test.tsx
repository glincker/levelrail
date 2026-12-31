import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { MetricChartCard } from './MetricChartCard'
import '@/test/allI18n'

const download = vi.hoisted(() => vi.fn())
vi.mock('../lib/csvExport', () => ({ downloadCsv: download }))

it('downloads the plotted rows as CSV', () => {
  const from = new Date('2026-08-30T00:00:00Z')
  render(
    <MetricChartCard
      title="Network I/O"
      unit="bytes"
      primaryLabel="Received"
      primaryColor="black"
      rows={[{ t: from.getTime(), primary: 10 }]}
      range={{ from, to: new Date('2026-08-30T01:00:00Z') }}
      isLoading={false}
    />,
  )
  fireEvent.click(
    screen.getByRole('button', { name: 'Download Network I/O data as CSV' }),
  )
  expect(download).toHaveBeenCalledWith('network-i-o.csv', [
    ['time', 'Received (bytes)'],
    ['2026-08-30T00:00:00.000Z', '10'],
  ])
})
