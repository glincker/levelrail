import { describe, expect, it } from 'vitest'
import { cronWords } from './cronWords'

describe('cronWords', () => {
  it.each([
    ['* * * * *', 'everyMinute', {}],
    ['*/15 * * * *', 'everyMinutes', { n: '15' }],
    ['5 * * * *', 'hourly', { minute: '05' }],
    ['@hourly', 'hourly', { minute: '00' }],
    ['0 */6 * * *', 'everyHours', { n: '6', minute: '00' }],
    ['30 3 * * *', 'daily', { time: '03:30' }],
    ['0 9 * * 1', 'weekly', { time: '09:00', day: 'Monday' }],
    ['0 9 * * 7', 'weekly', { time: '09:00', day: 'Sunday' }],
    ['0 4 1 * *', 'monthly', { time: '04:00', day: '1' }],
  ])('reads %s', (cron, key, values) => {
    expect(cronWords(cron, 'en')).toEqual({ key, values })
  })

  it.each([
    '*/45 * * * *',
    '0 9 * * 1-5',
    '0 9 1 1 *',
    '0 9 1 * 1',
    'not a cron',
  ])('stays silent for %s', (cron) => {
    expect(cronWords(cron, 'en')).toBeNull()
  })
})
