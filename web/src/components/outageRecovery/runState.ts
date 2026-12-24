import {
  canSend,
  rowKey,
  tickedByDefault,
  type ItemResult,
  type Recovery,
  type RecoveryItem,
  type StopReason,
} from '../../lib/outageRecovery'

export interface RunState {
  picked: Record<string, boolean>
  /** Fixed at the confirm click. */
  queue: RecoveryItem[]
  phase: 'idle' | 'running' | 'done'
  results: Record<string, ItemResult>
  stopped: StopReason | null
  /** Rows already sent, or maybe sent: never offered again on this visit. */
  sent: Record<string, 'started' | 'unclear'>
}

export type RunAction =
  | { type: 'pick'; keys: string[]; value: boolean }
  | { type: 'start'; items: RecoveryItem[] }
  | { type: 'result'; key: string; result: ItemResult }
  | { type: 'end'; stopped: StopReason | null }
  | { type: 'reset' }

export const initialRun: RunState = {
  picked: {},
  queue: [],
  phase: 'idle',
  results: {},
  stopped: null,
  sent: {},
}

export function runReducer(state: RunState, action: RunAction): RunState {
  switch (action.type) {
    case 'pick': {
      const picked = { ...state.picked }
      for (const key of action.keys) picked[key] = action.value
      return { ...state, picked }
    }
    case 'start':
      return {
        ...state,
        queue: action.items,
        phase: 'running',
        results: {},
        stopped: null,
      }
    case 'result': {
      const { key, result } = action
      const results = { ...state.results, [key]: result }
      if (result.state !== 'started' && result.state !== 'unclear') {
        return { ...state, results }
      }
      return {
        ...state,
        results,
        sent: { ...state.sent, [key]: result.state },
      }
    }
    case 'end':
      return { ...state, phase: 'done', stopped: action.stopped, picked: {} }
    case 'reset':
      return { ...initialRun, sent: state.sent }
  }
}

export function isPicked(state: RunState, item: RecoveryItem): boolean {
  const key = rowKey(item)
  if (!canSend(item) || state.sent[key]) return false
  return state.picked[key] ?? tickedByDefault(item)
}

export function selectedItems(state: RunState, data: Recovery): RecoveryItem[] {
  return data.kinds
    .flatMap((k) => (k.state === 'ok' ? k.items : []))
    .filter((i) => isPicked(state, i))
}

// ref: 374d78c64537
