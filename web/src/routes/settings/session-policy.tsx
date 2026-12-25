import { useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useQuery, useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ClockGlassIcon,
  LogOutGlassIcon,
  SettingsGlassIcon,
  ShieldCheckGlassIcon,
  UsersGlassIcon,
} from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import { SettingRow } from '../../components/settingsKit/SettingRow'
import { ModalShell } from '@/components/ui/modal-shell'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '@/components/settings/SettingsSkeletons'
import { InstanceLimitsForm } from '@/components/sessionPolicy/InstanceLimitsForm'
import {
  formatSpan,
  instanceDraftOf,
} from '@/components/sessionPolicy/policyModel'
import { SessionPolicyHero } from '@/components/sessionPolicy/SessionPolicyHero'
import { SignOutSection } from '@/components/sessionPolicy/SignOutSection'
import { TeamPolicyForm } from '@/components/sessionPolicy/TeamPolicyForm'
import { ApiError } from '@/lib/apiError'
import { parseGoDuration } from '@/lib/goDuration'
import type { SessionPolicy } from '../../queries/sessionPolicy'
import {
  effectiveSessionPolicyQueryOptions,
  instanceSessionPolicyQueryOptions,
  sessionPoliciesQueryOptions,
} from '../../queries/sessionPolicy'
import type { TeamResource } from '../../queries/teams'
import { teamListQueryOptions } from '../../queries/teams'

// Root only server-side: saving refuses a policy that would block the caller.
export const Route = createFileRoute('/settings/session-policy')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(sessionPoliciesQueryOptions()),
      queryClient.ensureQueryData(effectiveSessionPolicyQueryOptions()),
      queryClient.ensureQueryData(teamListQueryOptions()),
      // Never rejects, so an older server without this route still shows the team policies.
      queryClient.prefetchQuery(instanceSessionPolicyQueryOptions()),
    ]),
  component: SessionPolicyPage,
  pendingComponent: () => (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton icon />
      <SettingsCardSkeleton description={false} rows={3} />
    </div>
  ),
})

function Summary({ policy }: { policy?: SessionPolicy }) {
  const { t, i18n } = useTranslation('sso')
  if (!policy) {
    return <Badge variant="muted">{t('policy.noPolicy')}</Badge>
  }
  const span = (go: string) =>
    formatSpan(parseGoDuration(go) ?? 0, i18n.language)
  const parts = [
    policy.idle_timeout
      ? t('policy.summaryIdle', { value: span(policy.idle_timeout) })
      : '',
    policy.max_lifetime
      ? t('policy.summaryMaxAge', { value: span(policy.max_lifetime) })
      : '',
    policy.max_concurrent_sessions > 0
      ? t(
          policy.on_limit === 'reject'
            ? 'policy.summarySessionsReject'
            : 'policy.summarySessionsEvict',
          { count: policy.max_concurrent_sessions },
        )
      : '',
    policy.require_mfa ? t('policy.summaryMfa') : '',
    policy.ip_allowlist.length > 0
      ? t('policy.summaryAllow', { count: policy.ip_allowlist.length })
      : '',
  ].filter(Boolean)
  return (
    <span className="flex flex-wrap gap-1">
      {parts.map((part) => (
        <Badge key={part} variant="muted">
          {part}
        </Badge>
      ))}
    </span>
  )
}

function SessionPolicyPage() {
  const { t } = useTranslation(['sso', 'settingsSections'])
  const { data: policies } = useSuspenseQuery(sessionPoliciesQueryOptions())
  const { data: effective } = useSuspenseQuery(
    effectiveSessionPolicyQueryOptions(),
  )
  const { data: teams } = useSuspenseQuery(teamListQueryOptions())
  const instance = useQuery(instanceSessionPolicyQueryOptions())
  const [editing, setEditing] = useState<TeamResource | null>(null)
  const byTeam = new Map(policies.map((p) => [p.team_id, p]))

  return (
    <PageTemplate
      icon={<ClockGlassIcon size="1.4em" />}
      eyebrow={t('policy.eyebrow')}
      title={t('policy.title')}
      description={t('policy.description')}
      helpPath="/session-policy"
    >
      <SettingsPage pageKey="settings-session-policy">
        <div className="space-y-3">
          <SessionPolicyHero effective={effective} instance={instance.data} />
          <SettingsPageIndex
            label={t('sessionPolicyPage.sections.index', {
              ns: 'settingsSections',
            })}
          />
          <SettingsSectionList>
            <SettingsSection
              id="limits"
              icon={<ClockGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('policy.instance.title')}
            >
              {instance.data ? (
                <InstanceLimitsForm
                  key={JSON.stringify(instanceDraftOf(instance.data))}
                  policy={instance.data}
                />
              ) : instance.isError ? (
                <p className="p-4 text-sm text-muted-foreground">
                  {instance.error instanceof ApiError &&
                  instance.error.status === 404
                    ? t('policy.instance.unavailable')
                    : instance.error.message}
                </p>
              ) : (
                <SettingsCardSkeleton description={false} rows={3} />
              )}
            </SettingsSection>
            <SettingsSection
              id="teams"
              icon={<UsersGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('sessionPolicyPage.sections.teamsTitle', {
                ns: 'settingsSections',
              })}
              summary={t('sessionPolicyPage.sections.teamsSummary', {
                ns: 'settingsSections',
                with: policies.length,
                total: teams.length,
              })}
              modified={policies.length > 0}
              keywords={teams.map((team) => team.name).join(' ')}
            >
              {teams.map((team) => (
                <SettingRow
                  key={team.id}
                  id={`team-${team.id}`}
                  label={team.name}
                  status={<Summary policy={byTeam.get(team.id)} />}
                  control={
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => setEditing(team)}
                    >
                      <SettingsGlassIcon size="1.4em" aria-hidden="true" />
                      {t('policy.edit')}
                    </Button>
                  }
                />
              ))}
            </SettingsSection>
            <SettingsSection
              id="sign-out"
              icon={<LogOutGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('policy.signOut.title')}
              description={t('policy.signOut.summary')}
            >
              <SignOutSection policy={instance.data} />
            </SettingsSection>
            <SettingsSection
              id="recovery"
              icon={<ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('policy.recoveryTitle')}
              summary={t('sessionPolicyPage.sections.recoverySummary', {
                ns: 'settingsSections',
                address: effective.your_address,
              })}
              attention={
                effective.address_allowed
                  ? undefined
                  : {
                      label: t('sessionPolicyPage.sections.addressBlocked', {
                        ns: 'settingsSections',
                        address: effective.your_address,
                      }),
                    }
              }
              keywords={t('sessionPolicyPage.sections.recoveryKeywords', {
                ns: 'settingsSections',
              })}
            >
              <p className="p-4 text-sm text-muted-foreground">
                {t('policy.recoveryBody')}
              </p>
            </SettingsSection>
          </SettingsSectionList>
        </div>
      </SettingsPage>
      <ModalShell
        open={editing !== null}
        onOpenChange={(open) => {
          if (!open) setEditing(null)
        }}
        size="lg"
        keepOpenOnOutsidePress
        title={t('policy.sheetTitle', { team: editing?.name ?? '' })}
      >
        {editing ? (
          <TeamPolicyForm
            key={editing.id}
            teamId={editing.id}
            policy={byTeam.get(editing.id)}
            address={effective.your_address}
            onDone={() => setEditing(null)}
          />
        ) : null}
      </ModalShell>
    </PageTemplate>
  )
}
