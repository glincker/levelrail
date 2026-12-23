import { useCallback, useState } from 'react'
import {
  LAYERS_KEY,
  LAYERS_PARAM,
  defaultLayerState,
  parseLayersParam,
  parseStoredLayers,
  revealAll,
  stringifyLayers,
  type LayerId,
  type LayerState,
} from '../../lib/canvasLayers'

function readUrl(): LayerState | null {
  try {
    return parseLayersParam(
      new URLSearchParams(window.location.search).get(LAYERS_PARAM),
    )
  } catch {
    return null
  }
}

function readStored(): LayerState | null {
  try {
    return parseStoredLayers(localStorage.getItem(LAYERS_KEY))
  } catch {
    return null
  }
}

// The URL wins over the browser copy. Wall keeps its own in-memory copy of
// defaults plus URL, so a wall screen never inherits or writes a person's layers.
export function useCanvasLayers(wall: boolean) {
  const [saved, setSaved] = useState<LayerState>(
    () => readUrl() ?? readStored() ?? defaultLayerState(),
  )
  const [wallState, setWallState] = useState<LayerState>(
    () => readUrl() ?? defaultLayerState(),
  )
  const state = wall ? wallState : saved

  const update = useCallback(
    (next: LayerState) => {
      if (wall) {
        setWallState(next)
        return
      }
      setSaved(next)
      try {
        localStorage.setItem(LAYERS_KEY, stringifyLayers(next))
      } catch {
        // Storage can be blocked; the layers still apply for this visit.
      }
    },
    [wall],
  )
  const toggleLayer = useCallback(
    (id: LayerId) =>
      update({
        ...state,
        layers: { ...state.layers, [id]: !state.layers[id] },
      }),
    [state, update],
  )
  const setShowEmpty = useCallback(
    (on: boolean) => update({ ...state, showEmpty: on }),
    [state, update],
  )
  const toggleLatency = useCallback(
    () => update({ ...state, latency: state.latency === false }),
    [state, update],
  )
  const reveal = useCallback(() => update(revealAll(state)), [state, update])
  // A saved view replaces the whole set, through update so storage stays coherent.
  const setAll = useCallback((next: LayerState) => update(next), [update])
  return { state, toggleLatency, toggleLayer, setShowEmpty, reveal, setAll }
}

// ref: 5a25d728715a
