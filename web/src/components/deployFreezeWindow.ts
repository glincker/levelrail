import type { FreezeWindow } from '../queries/deployFreeze'

export const EMPTY_WINDOW: FreezeWindow = {
  cron: '0 17 * * 5',
  duration: '64h',
  timezone: 'UTC',
  reason: '',
}

// ref: 1c0f0a9828b4
