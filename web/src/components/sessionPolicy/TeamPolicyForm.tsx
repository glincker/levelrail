import { useId, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { InfoTip } from '@/components/ui/info-tip'
import { ModalFooter } from '@/components/ui/modal-shell'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  instanceSessionPolicyQueryOptions,
  sessionPolicyImpactQueryOptions,
  useClearSessionPolicy,
  useSaveSessionPolicy,
  type SessionPolicy,
} from '@/queries/sessionPolicy'
import { DurationChips } from './DurationChips'
import { NetworkPicker } from './NetworkPicker'
import {
  DAY,
  HOUR,
  IDLE_RANGE,
  inRange,
  instanceDraftOf,
  LIFETIME_RANGE,
  matchProfile,
  MINUTE,
  stricter,
  TEAM_PROFILES,
  teamDraftOf,
  teamInputOf,
  type TeamDraft,
} from './policyModel'
import { ProfileCards } from './ProfileCards'
import { SessionCap } from './SessionCap'
import { usePolicySentence } from './usePolicySentence'

const IDLE_PRESETS = [30 * MINUTE, HOUR, 8 * HOUR, DAY]
const LIFETIME_PRESETS = [8 * HOUR, DAY, 7 * DAY, 30 * DAY]

/** TeamPolicyForm edits one team's session policy, starting from a recommended profile. */
export function TeamPolicyForm({
  teamId,
  policy,
  address,
  onDone,
}: {
  teamId: string
  policy?: SessionPolicy
  address: string
  onDone: () => void
}) {
  const { t } = useTranslation('sso')
  const mfaId = useId()
  const save = useSaveSessionPolicy()
  const clear = useClearSessionPolicy()
  const [confirmClear, setConfirmClear] = useState(false)
  const instance = useQuery(instanceSessionPolicyQueryOptions()).data
  const impact = useQuery(sessionPolicyImpactQueryOptions(teamId)).data
  const [draft, setDraft] = useState(() => teamDraftOf(policy))
  const sentence = usePolicySentence()
  const set = (patch: Partial<TeamDraft>) =>
    setDraft((d) => ({ ...d, ...patch }))
  const valid =
    inRange(draft.idle, IDLE_RANGE, true) &&
    inRange(draft.lifetime, LIFETIME_RANGE, true)
  const error = save.error ?? clear.error

  // The instance limits still apply, so the sentence shows what people will really get.
  const limits = instance ? instanceDraftOf(instance) : null
  const lifetime = stricter(draft.lifetime, limits?.lifetime ?? 0)
  const idle = stricter(draft.idle, limits?.idle ?? 0)
  const tightened =
    valid &&
    limits !== null &&
    (lifetime !== draft.lifetime || idle !== draft.idle)
  const summary = [
    sentence({ idle, lifetime }),
    draft.sessions > 0
      ? t('policy.sentence.sessions', { max: draft.sessions })
      : '',
    draft.mfa ? t('policy.sentence.mfa') : '',
    draft.networks.length > 0
      ? t('policy.sentence.networks', { list: draft.networks.join(', ') })
      : '',
  ]
    .filter(Boolean)
    .join(' ')

  return (
    <form
      className="space-y-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (!valid) return
        save.mutate(
          { teamId, input: teamInputOf(draft) },
          {
            onSuccess: () => {
              toast.add({ title: t('policy.saved'), type: 'success' })
              onDone()
            },
          },
        )
      }}
    >
      <ProfileCards
        value={matchProfile(TEAM_PROFILES, draft)}
        onSelect={(id) => set(TEAM_PROFILES[id])}
        results={{
          relaxed: t('policy.profile.teamRelaxed'),
          balanced: t('policy.profile.teamBalanced'),
          strict: t('policy.profile.teamStrict'),
        }}
      />
      <DurationChips
        label={t('policy.idle')}
        info={t('policy.form.idleInfo')}
        value={draft.idle}
        onChange={(value) => set({ idle: value })}
        presets={IDLE_PRESETS}
        range={IDLE_RANGE}
        offLabel={t('policy.form.off')}
      />
      <DurationChips
        label={t('policy.maxAge')}
        info={t('policy.form.lifetimeInfo')}
        value={draft.lifetime}
        onChange={(value) => set({ lifetime: value })}
        presets={LIFETIME_PRESETS}
        range={LIFETIME_RANGE}
        offLabel={t('policy.form.off')}
      />
      <SessionCap
        value={draft.sessions}
        onChange={(value) => set({ sessions: value })}
        onLimit={draft.onLimit}
        onLimitChange={(value) => set({ onLimit: value })}
      />
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <p className="flex items-center gap-1 text-sm font-medium">
            <label htmlFor={mfaId}>{t('policy.requireMfa')}</label>
            <InfoTip
              label={t('policy.form.about', { name: t('policy.requireMfa') })}
            >
              {t('policy.requireMfaHelp')}
            </InfoTip>
          </p>
          {impact?.known ? (
            <p className="text-xs text-muted-foreground">
              {impact.without_second_factor === 0
                ? t('policy.form.mfaAllReady')
                : t('policy.form.mfaImpact', {
                    missing: impact.without_second_factor,
                    total: impact.members,
                  })}
            </p>
          ) : null}
        </div>
        <Switch
          id={mfaId}
          checked={draft.mfa}
          onCheckedChange={(checked) => set({ mfa: checked })}
        />
      </div>
      <NetworkPicker
        value={draft.networks}
        onChange={(networks) => set({ networks })}
        address={address}
      />
      {error ? (
        <p role="alert" className="text-sm text-tone-danger">
          {error.message}
        </p>
      ) : null}
      <ModalFooter
        status={
          <span aria-live="polite" className="text-sm">
            {valid ? summary : t('policy.form.fixFirst')}
            {tightened ? (
              <span className="block text-xs text-muted-foreground">
                {t('policy.form.instanceWins')}
              </span>
            ) : null}
          </span>
        }
      >
        {policy ? (
          <Button
            type="button"
            variant="destructive"
            disabled={clear.isPending}
            onClick={() => setConfirmClear(true)}
          >
            <TrashGlassIcon size="1.4em" aria-hidden="true" />
            {t('policy.clear')}
          </Button>
        ) : null}
        <Button type="submit" disabled={!valid || save.isPending}>
          {t('policy.save')}
        </Button>
      </ModalFooter>
      <ConfirmDialog
        open={confirmClear}
        onOpenChange={setConfirmClear}
        title={t('policy.clearTitle')}
        description={t('policy.clearBody')}
        confirmLabel={t('policy.clear')}
        tone="destructive"
        pending={clear.isPending}
        error={clear.error?.message ?? null}
        onConfirm={() => {
          clear.mutate(teamId, {
            onSuccess: () => {
              setConfirmClear(false)
              toast.add({ title: t('policy.cleared'), type: 'success' })
              onDone()
            },
          })
        }}
      />
    </form>
  )
}
