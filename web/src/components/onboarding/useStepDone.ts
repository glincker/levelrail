import { useQuery } from '@tanstack/react-query'
import { connectionState } from '../../lib/oauthProviders'
import { guideStep } from '../../lib/setupGuide'
import { preferencesQueryOptions } from '../../queries/accountSelf'
import { backupTargetListQueryOptions } from '../../queries/backupTargets'
import { emailStatusQueryOptions } from '../../queries/emailSettings'
import { oauthSettingsQueryOptions } from '../../queries/oauth'
import { sessionQueryOptions } from '../../queries/security'
import { setupGuideQueryOptions } from '../../queries/setupGuide'
import type { OnboardingStepId } from './onboardingSteps'

/** useStepDone lists the steps the server says are set up; admin reads never run for members. */
export function useStepDone(root: boolean): ReadonlySet<OnboardingStepId> {
  const session = useQuery({ ...sessionQueryOptions(), retry: false })
  const prefs = useQuery({ ...preferencesQueryOptions(), retry: false })
  const admin = { enabled: root, retry: false }
  const guide = useQuery({ ...setupGuideQueryOptions(), ...admin })
  const oauth = useQuery({ ...oauthSettingsQueryOptions(), ...admin })
  const email = useQuery({ ...emailStatusQueryOptions(), ...admin })
  const targets = useQuery({ ...backupTargetListQueryOptions(), ...admin })

  const p = prefs.data
  const checks: [OnboardingStepId, boolean][] = [
    ['profile', Boolean(session.data?.display_name)],
    ['preferences', Boolean(p?.theme || p?.timezone || p?.language)],
    ['address', guideStep(guide.data, 'access')?.state === 'done'],
    [
      'signin',
      oauth.data?.some((s) => connectionState(s) === 'connected') ?? false,
    ],
    ['email', email.data?.configured ?? false],
    ['backups', (targets.data?.length ?? 0) > 0],
  ]
  return new Set(checks.filter(([, done]) => done).map(([id]) => id))
}

// ref: dde62e5a8c38
