import { createContext, useContext } from 'react'
import type { OnboardingIntent, OnboardingRun } from '../../lib/onboardingRun'
import type { CreateInviteResponse } from '../../queries/invites'
import type { BrandIconName } from '../BrandIcon'
import type { InviteMail } from '../invite/InviteLinkPanel'
import type { OnboardingStepId } from './onboardingSteps'

/** What the invite step keeps while another step is open; links live in memory only. */
export interface InviteDraft {
  email: string
  role: string
  made: { invite: CreateInviteResponse; mail: InviteMail }[]
}

/** What is being picked or typed right now, before anything is saved; the picture shows it. */
export interface OnboardingDraft {
  source?: BrandIconName
  template?: string
  app?: string
  domain?: string
  invite?: InviteDraft
  /** The step that sent the person to email setup and waits for them. */
  returnTo?: 'invite'
}

export interface OnboardingFlowValue {
  run: OnboardingRun
  /** The picked answer, or the recommended one until something is picked. */
  intent: OnboardingIntent
  recommended: OnboardingIntent
  draft: OnboardingDraft
  setDraft: (patch: OnboardingDraft) => void
  update: (patch: Partial<OnboardingRun>) => void
  goTo: (step: OnboardingStepId) => void
}

export const OnboardingFlowContext = createContext<OnboardingFlowValue | null>(
  null,
)

export function useOnboardingFlow(): OnboardingFlowValue {
  const value = useContext(OnboardingFlowContext)
  if (!value) throw new Error('useOnboardingFlow needs the onboarding flow')
  return value
}

// ref: 482b3bf2a554
