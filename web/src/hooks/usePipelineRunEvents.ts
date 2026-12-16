import { useEffect, useReducer } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import {
  EMPTY_LIVE,
  parsePipelineEvent,
  reduceLive,
  type LiveRunState,
  type PipelineStreamEvent,
} from '../lib/pipelineRunEvents'
import { pipelineEventsUrl } from '../queries/pipelineRunActions'
import { pipelineKeys } from '../queries/pipelines'
import type { RunTarget } from '../lib/pipelineScope'

const EVENT_NAMES = ['status', 'stage', 'cache', 'end'] as const

type Action = PipelineStreamEvent | { type: 'reset' }

function reducer(state: LiveRunState, action: Action): LiveRunState {
  return action.type === 'reset' ? EMPTY_LIVE : reduceLive(state, action)
}

// Follows the typed run events. The run query keeps polling underneath, so a
// failed stream only clears the live overlay and polling carries on.
export function usePipelineRunEvents(
  app: RunTarget,
  runId: string,
  enabled: boolean,
): LiveRunState {
  const qc = useQueryClient()
  const [live, dispatch] = useReducer(reducer, EMPTY_LIVE)

  useEffect(() => {
    if (!enabled || typeof EventSource === 'undefined') return
    const es = new EventSource(pipelineEventsUrl(app, runId))
    es.onerror = () => {
      dispatch({ type: 'reset' })
    }
    for (const name of EVENT_NAMES) {
      es.addEventListener(name, (e) => {
        const ev = parsePipelineEvent(name, (e as MessageEvent<string>).data)
        if (!ev) return
        dispatch(ev)
        void qc.invalidateQueries({ queryKey: pipelineKeys.run(app, runId) })
        if (ev.type === 'end') {
          es.close()
        }
      })
    }
    return () => {
      es.close()
      dispatch({ type: 'reset' })
    }
  }, [app, runId, enabled, qc])

  return live
}
