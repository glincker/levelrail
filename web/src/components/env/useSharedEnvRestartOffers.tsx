import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { SharedEnvScope } from '../../queries/sharedEnv'
import {
  buildOffer,
  EMPTY_OFFER,
  mergeOffers,
  type ApplyOffer,
  type KeyChanges,
} from '../../lib/sharedEnvApply'
import {
  fetchSharedEnvUsage,
  type SharedKeyUsage,
} from '../../queries/sharedEnvUsage'
import { SharedEnvApplyPanel } from './SharedEnvApplyPanel'

interface OfferPanel {
  id: number
  offer: ApplyOffer
}

// The restart panels for one scope's saved changes. Key the caller by scope and id.
export function useSharedEnvRestartOffers(scope: SharedEnvScope, id: string) {
  const { t } = useTranslation('environments')
  // At most the running (or just finished) panel and the one waiting for it.
  const [panels, setPanels] = useState<OfferPanel[]>([])
  const [checkError, setCheckError] = useState<string>()
  const [runningId, setRunningId] = useState<number>()
  // Read after awaits, where the state of the render is stale.
  const running = useRef<number>(undefined)
  // Apps an earlier save left on the old value, offered again with the next one.
  const carry = useRef<ApplyOffer>(EMPTY_OFFER)
  // What was saved while a run was going.
  const held = useRef<ApplyOffer>(EMPTY_OFFER)
  const panelIds = useRef(0)
  const saves = useRef(0)

  async function offerRestart(
    changes: KeyChanges,
    usageBefore?: SharedKeyUsage[],
  ) {
    if (changes.changed.length === 0) return
    const n = ++saves.current
    try {
      if (!usageBefore) throw new Error('')
      const after = await fetchSharedEnvUsage(scope, id)
      const fresh = buildOffer(changes, usageBefore, after)
      const busy = running.current
      const target = busy === undefined ? carry : held
      target.current = mergeOffers(target.current, fresh)
      if (n !== saves.current) return
      setCheckError(undefined)
      showOffer(target.current, busy)
    } catch (err) {
      if (n !== saves.current) return
      setCheckError(err instanceof Error ? err.message : '')
      const busy = running.current
      setPanels((prev) => prev.filter((p) => p.id === busy))
    }
  }

  // Keeps the panel named by keep (a run going or just over) above the new one.
  function showOffer(offer: ApplyOffer, keep?: number) {
    const next = { id: ++panelIds.current, offer }
    setPanels((prev) => [...prev.filter((p) => p.id === keep), next])
  }

  function started(panelId: number) {
    running.current = panelId
    setRunningId(panelId)
  }

  function finished(panelId: number, left: string[]) {
    running.current = undefined
    setRunningId(undefined)
    const prior =
      left.length > 0 ? { ...carry.current, apps: left } : EMPTY_OFFER
    const waiting = held.current
    held.current = EMPTY_OFFER
    if (waiting === EMPTY_OFFER) {
      carry.current = prior
      return
    }
    carry.current = mergeOffers(prior, waiting)
    showOffer(carry.current, panelId)
  }

  const offers = (
    <>
      {panels.map((panel, i) => (
        <SharedEnvApplyPanel
          key={panel.id}
          offer={panel.offer}
          blocked={runningId !== undefined && runningId !== panel.id}
          superseded={i < panels.length - 1}
          onStart={() => {
            started(panel.id)
          }}
          onFinished={(left) => {
            finished(panel.id, left)
          }}
        />
      ))}
      {checkError !== undefined ? (
        <p role="alert" className="text-sm text-destructive">
          {t('sharedApply.checkFailed', { error: checkError })}
        </p>
      ) : null}
    </>
  )

  return { offerRestart, offers }
}

// ref: 7ab86d072ca4
