import { useQuery } from '@tanstack/react-query'
import { useExperimentalFeatures } from '@/hooks/useExperimental'
import { useUiMode } from '@/hooks/useUiMode'
import { isFeatureVisible } from '../../lib/experimental'
import { connectionState } from '../../lib/oauthProviders'
import { guideStep } from '../../lib/setupGuide'
import { isUntouchedZone } from '../../lib/zoneTime'
import { preferencesQueryOptions } from '../../queries/accountSelf'
import { agentIdentityListQueryOptions } from '../../queries/agentIdentities'
import { backupTargetListQueryOptions } from '../../queries/backupTargets'
import { emailStatusQueryOptions } from '../../queries/emailSettings'
import {
  connectionCount,
  gitProvidersQueryOptions,
} from '../../queries/gitProviders'
import { inviteListQueryOptions } from '../../queries/invites'
import { useCliTokenRows } from '../../queries/myCredentials'
import { notificationChannelListQueryOptions } from '../../queries/notificationChannels'
import { oauthSettingsQueryOptions } from '../../queries/oauth'
import { pluginsQueryOptions } from '../../queries/plugins'
import { sessionQueryOptions } from '../../queries/security'
import { setupGuideQueryOptions } from '../../queries/setupGuide'
import { systemDoctorQueryOptions } from '../../queries/systemDoctor'
import { twoFactorStatusQueryOptions } from '../../queries/twoFactor'
import { policyQueryOptions } from '../../queries/upgradeSchedule'
import { userListQueryOptions } from '../../queries/users'
import type { OnboardingStepId } from './onboardingSteps'

/** useStepDone lists the steps the server says are set up; admin reads never run for members. */
export function useStepDone(
  root: boolean,
  /** The optional steps ask for more; their reads wait until one is near. */
  optional = false,
): ReadonlySet<OnboardingStepId> {
  const session = useQuery({ ...sessionQueryOptions(), retry: false })
  const prefs = useQuery({ ...preferencesQueryOptions(), retry: false })
  const admin = { enabled: root, retry: false }
  const guide = useQuery({ ...setupGuideQueryOptions(), ...admin })
  const oauth = useQuery({ ...oauthSettingsQueryOptions(), ...admin })
  const email = useQuery({ ...emailStatusQueryOptions(), ...admin })
  const targets = useQuery({ ...backupTargetListQueryOptions(), ...admin })
  const later = { enabled: root && optional, retry: false }
  // Before that, the report the server step already fetched is enough.
  const doctor = useQuery({ ...systemDoctorQueryOptions(), ...later })
  const git = useQuery({ ...gitProvidersQueryOptions(), ...later })
  const twoFactor = useQuery({ ...twoFactorStatusQueryOptions(), ...later })
  const channels = useQuery({
    ...notificationChannelListQueryOptions(),
    ...later,
  })
  // The time zone step is on the main path, so this read cannot wait.
  const policy = useQuery({ ...policyQueryOptions(), ...admin })
  const users = useQuery({ ...userListQueryOptions(), ...later })
  const invites = useQuery({ ...inviteListQueryOptions(), ...later })
  const agents = useQuery({ ...agentIdentityListQueryOptions(), ...later })
  const cli = useCliTokenRows(later.enabled)
  const pluginsOn = isFeatureVisible('plugins', useExperimentalFeatures())
  const plugins = useQuery({
    ...pluginsQueryOptions(),
    enabled: later.enabled && pluginsOn,
    retry: false,
    refetchInterval: false,
  })
  const { mode } = useUiMode()

  const p = prefs.data
  const report = doctor.data?.checks ?? []
  const checks: [OnboardingStepId, boolean][] = [
    ['app', guideStep(guide.data, 'first_app')?.state === 'done'],
    ['server', report.length > 0 && !report.some((c) => c.status === 'fail')],
    ['profile', Boolean(session.data?.display_name)],
    ['preferences', Boolean(p?.theme || p?.timezone || p?.language)],
    [
      'timezone',
      Boolean(policy.data?.updated_at && !isUntouchedZone(policy.data)),
    ],
    ['address', guideStep(guide.data, 'access')?.state === 'done'],
    [
      'signin',
      oauth.data?.some((s) => connectionState(s) === 'connected') ?? false,
    ],
    ['email', email.data?.configured ?? false],
    ['backups', (targets.data?.length ?? 0) > 0],
    ['git', connectionCount(git.data) > 0],
    ['twofactor', twoFactor.data?.enabled ?? false],
    ['notifications', (channels.data?.length ?? 0) > 0],
    ['updates', Boolean(policy.data && policy.data.mode !== 'off')],
    [
      'invite',
      (users.data?.length ?? 0) > 1 || (invites.data?.length ?? 0) > 0,
    ],
    ['cli', cli.data?.some((r) => r.status !== 'expired') ?? false],
    ['agent', (agents.data?.agents.length ?? 0) > 0],
    ['extensions', (plugins.data?.length ?? 0) > 0],
    ['usage', mode !== null],
  ]
  return new Set(checks.filter(([, done]) => done).map(([id]) => id))
}

// ref: dde62e5a8c38
