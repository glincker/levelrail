import { describe, expect, it } from 'vitest'
import { scheduleToCron } from './scheduleWords'

// The same table as cmd/levelrail-cli/schedule_words_test.go.
describe('scheduleToCron', () => {
  it.each([
    ['every 15 minutes', '*/15 * * * *'],
    ['every minute', '* * * * *'],
    ['every 6 hours', '0 */6 * * *'],
    ['every 24 hours', '0 0 * * *'],
    ['hourly', '0 * * * *'],
    ['daily at 3am', '0 3 * * *'],
    ['every day at 03:00', '0 3 * * *'],
    ['weekdays at 9:30', '30 9 * * 1-5'],
    ['weekends at 8', '0 8 * * 0,6'],
    ['mondays at 14:00', '0 14 * * 1'],
    ['mon,wed,fri at 6pm', '0 18 * * 1,3,5'],
    ['Mon, Wed at 12am', '0 0 * * 1,3'],
    ['monthly on the 1st at 2am', '0 2 1 * *'],
    ['every sunday at 4am', '0 4 * * 0'],
  ])('%s', (input, cron) => {
    expect(scheduleToCron(input)).toEqual({ type: 'cron', cron })
  })

  it.each([
    '*/5 * * * *',
    '0 9 * * MON-FRI',
    '@daily',
    '@every 90m',
    'not-a-cron',
    '',
  ])('leaves %j alone', (input) => {
    expect(scheduleToCron(input)).toEqual({ type: 'passthrough' })
  })

  it.each([
    ['every 7 minutes', ['every 6 minutes', 'every 10 minutes']],
    ['every 45 minutes', ['every 30 minutes', 'every 60 minutes']],
    ['every 5 hours', ['every 4 hours', 'every 6 hours']],
  ])('refuses %s with the nearest choices', (input, nearest) => {
    expect(scheduleToCron(input)).toEqual({ type: 'interval', nearest })
  })

  it.each([
    ['monthly on the 31st at 2am', 'monthDay'],
    ['weekdays', 'unreadable'],
    ['now and then', 'unreadable'],
    ['daily at 25:00', 'unreadable'],
    ['daily at 13pm', 'unreadable'],
  ])('refuses %s', (input, type) => {
    expect(scheduleToCron(input)).toEqual({ type })
  })
})
