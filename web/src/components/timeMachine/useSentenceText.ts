import { useTranslation } from 'react-i18next'
import type { Snapshot } from '../../types/timeMachine'
import { rowSentence } from './sentence'

export function useSentenceText() {
  const { t } = useTranslation('timeMachine')
  return (snapshot: Snapshot) => {
    const s = rowSentence(snapshot)
    let who = s.actors.join(', ') || t('row.server')
    if (s.moreActors > 0)
      who = t('row.moreActors', { who, count: s.moreActors })
    const parts = s.changes.map((c) => t(`row.${c.op}`, { name: c.name }))
    if (s.moreChanges > 0)
      parts.push(t('row.moreChanges', { count: s.moreChanges }))
    return { who, what: parts.join(', ') || t('row.noChanges') }
  }
}

// ref: d31958671b1b
