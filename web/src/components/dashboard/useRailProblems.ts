import { useTranslation } from 'react-i18next'
import { statusBucket } from '../../lib/appsListView'
import { buildProblems, type Problem } from '../../lib/dashboardProblems'
import { attentionToSuggestions } from '../../lib/fleetSuggestions'
import { errorCause } from '../../lib/plainError'
import { useDatabases } from '../../queries/databases'
import { useDashboardAttention } from './useDashboardAttention'
import { useDiskOver } from './useFleetHeadline'
import { useRecoveryWarning } from './useRecoveryState'
import { statusText } from '../../lib/statusText'

export const RECOVERY_ID = 'recovery'

const headline = (key: Problem['headline']['key'], name: string) => ({
  key,
  name,
  count: 1,
  port: '',
})

/** Everything wrong right now, worst first: the attention feed plus what only the lists and checks know. */
export function useRailProblems() {
  const { t } = useTranslation(['dashboard', 'recovery'])
  useTranslation('statusText', { useSuspense: false })
  const attention = useDashboardAttention()
  const databases = useDatabases().data ?? []
  const recovery = useRecoveryWarning()
  const disk = useDiskOver()

  const problems: Problem[] = buildProblems(
    attention.visible,
    attentionToSuggestions(attention.visible, t),
  )
  // The attention feed has no item for a broken database, only the list does.
  for (const { name, provision_state, status } of databases) {
    if (statusBucket({ status }) !== 'failing') continue
    const raw = status.message ?? status.reason ?? statusText(status.label)
    const down =
      provision_state === 'failed' ||
      /^(Create|Start)Failed/.test(status.reason ?? '')
    problems.push({
      id: `database:${name}`,
      ids: [],
      tone: 'danger',
      resource: 'database',
      name,
      headline: headline(down ? 'appStart' : 'appFailing', name),
      why: errorCause(raw) ?? 'unknown',
      action: {
        key: 'review',
        label: t('needsAttention.openDatabase'),
        spec: { kind: 'path', to: `/databases/${encodeURIComponent(name)}` },
      },
      raw,
    })
  }
  // The feed raises its own item once space is critical.
  if (
    disk !== undefined &&
    !attention.visible.some((i) => /^(disk|node_capacity)/.test(i.id))
  ) {
    const text = t('greeting.disk', { percent: disk })
    problems.push({
      id: 'cleanup',
      ids: [],
      tone: 'warning',
      resource: 'server',
      name: text,
      headline: headline('plain', text),
      why: 'capacity',
      action: {
        key: 'cleanup',
        spec: { kind: 'path', to: '/storage', search: { drawer: 'cleanup' } },
      },
      raw: text,
    })
  }
  if (recovery) {
    const text =
      recovery.state === 'gaps'
        ? t('recovery:summary.gaps', { count: recovery.gaps })
        : t('recovery:summary.not_setup')
    problems.push({
      id: RECOVERY_ID,
      ids: [],
      tone: 'warning',
      resource: 'database',
      name: text,
      headline: headline('plain', text),
      why: 'backup',
      action: { key: 'backup', spec: { kind: 'path', to: '/backups' } },
      raw: text,
    })
  }
  problems.sort(
    (a, b) => Number(b.tone === 'danger') - Number(a.tone === 'danger'),
  )
  return {
    problems,
    snoozed: attention.snoozed,
    isLoading: attention.isLoading,
    incomplete: attention.incomplete,
  }
}

// ref: 79e0525617dc
