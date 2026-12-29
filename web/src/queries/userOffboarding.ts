// Plan and run of offboarding a person (internal/api/users_offboarding.go).

import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'
import { userKeys, type UserResource } from './users'

export interface OffboardingItem {
  kind: string
  id: string
  name: string
  target?: string
  // The API token it runs with, absent when it runs as the person.
  via_token_id?: string
}

export interface OffboardingBlocker {
  code: string
  resource_id?: string
  resource_name?: string
  fix_path: string
  // Blocks removing the account but not disabling it.
  removal_only: boolean
}

export interface UserOffboardingPlan {
  user: {
    id: string
    email: string
    display_name: string
    abilities: string[]
    disabled: boolean
  }
  memberships: { team_id: string; team_name: string; role: string }[]
  tokens: {
    id: string
    name: string
    kind: string
    last_used_at?: string
    expires_at?: string
  }[]
  sessions: {
    id: string
    browser: string
    device: string
    address: string
    last_seen_at: string
  }[]
  invites: OffboardingItem[]
  mailboxes: { address: string; team_id: string }[]
  stops: OffboardingItem[]
  stays: OffboardingItem[]
  not_tracked: string[]
  blockers: OffboardingBlocker[]
  can_remove: boolean
  can_disable: boolean
  plan_hash: string
}

export interface OffboardUserResult {
  user_id: string
  email: string
  outcome: 'removed' | 'disabled' | 'incomplete'
  steps: {
    step: string
    status: 'done' | 'nothing_to_do' | 'failed' | 'not_run' | 'pending'
    count: number
    error?: string
  }[]
  // Mailboxes the mail server did not suspend, they still accept sign-in.
  pending_mailboxes?: string[]
}

export interface OffboardUserRequest {
  id: string
  planHash: string
  keepUser: boolean
}

// Outside the users keys: a list refresh must not swap the plan under the typed email.
export const userOffboardingKey = (id: string) => ['user-offboarding', id]

const offboardingUrl = (id: string) =>
  `/api/v1/users/${encodeURIComponent(id)}/offboarding`

export async function fetchUserOffboarding(
  id: string,
): Promise<UserOffboardingPlan> {
  return apiRequest<UserOffboardingPlan>(offboardingUrl(id), {
    fallbackMessage: 'read offboarding plan failed',
  })
}

async function offboardUser(
  req: OffboardUserRequest,
): Promise<OffboardUserResult> {
  return apiRequest<OffboardUserResult>(offboardingUrl(req.id), {
    method: 'POST',
    body: { plan_hash: req.planHash, keep_user: req.keepUser },
    fallbackMessage: 'offboard user failed',
  })
}

export function useOffboardUser() {
  return useApiMutation<OffboardUserResult, OffboardUserRequest>({
    fn: offboardUser,
    invalidate: [userKeys.list()],
  })
}

async function enableUser(id: string): Promise<UserResource> {
  return apiRequest<UserResource>(
    `/api/v1/users/${encodeURIComponent(id)}/enable`,
    { method: 'POST', fallbackMessage: 'enable user failed' },
  )
}

export function useEnableUser() {
  return useApiMutation<UserResource, string>({
    fn: enableUser,
    invalidate: [userKeys.list()],
  })
}

// ref: f98b27825c25
