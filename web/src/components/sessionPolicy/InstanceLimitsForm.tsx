import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import {
  useSaveInstanceSessionPolicy,
  type InstanceSessionPolicy,
  type SessionLimitConflict,
} from '@/queries/sessionPolicy'
import { DurationChips } from './DurationChips'
import {
  DAY,
  formatSpan,
  HOUR,
  IDLE_RANGE,
  inRange,
  INSTANCE_PROFILES,
  instanceDraftOf,
  instanceInputOf,
  LIFETIME_RANGE,
  matchInstanceProfile,
  MINUTE,
  NOTICE_RANGE,
  REMEMBER_RANGE,
  type InstanceDraft,
} from './policyModel'
import { ProfileCards } from './ProfileCards'
import { SessionCap } from './SessionCap'
import { usePolicySentence } from './usePolicySentence'

const LIFETIME_PRESETS = [8 * HOUR, DAY, 7 * DAY, 30 * DAY]
const IDLE_PRESETS = [30 * MINUTE, HOUR, 8 * HOUR, DAY]
const REMEMBER_PRESETS = [7 * DAY, 30 * DAY, 90 * DAY]
const KEPT_IDLE_PRESETS = [DAY, 7 * DAY, 30 * DAY]
const NOTICE_PRESETS = [2 * MINUTE, 5 * MINUTE, 15 * MINUTE]

/** The limits for everyone: how long a session lasts, and when it ends early. */
export function InstanceLimitsForm({
  policy,
}: {
  policy: InstanceSessionPolicy
}) {
  const { t, i18n } = useTranslation('sso')
  const save = useSaveInstanceSessionPolicy()
  const saved = instanceDraftOf(policy)
  const [draft, setDraft] = useState(saved)
  const [conflict, setConflict] = useState<SessionLimitConflict | null>(null)
  const sentence = usePolicySentence()
  const [details, setDetails] = useState(
    () => matchInstanceProfile(saved) === null,
  )
  const set = (patch: Partial<InstanceDraft>) =>
    setDraft((d) => ({ ...d, ...patch }))
  const rememberShort = draft.remember > 0 && draft.remember <= draft.lifetime
  const valid =
    inRange(draft.idle, IDLE_RANGE, true) &&
    inRange(draft.lifetime, LIFETIME_RANGE) &&
    inRange(draft.remember, REMEMBER_RANGE, true) &&
    inRange(draft.notice, NOTICE_RANGE) &&
    (draft.remember === 0 || inRange(draft.rememberIdle, IDLE_RANGE, true)) &&
    !rememberShort
  const changed = JSON.stringify(draft) !== JSON.stringify(saved)
  const days = new Intl.NumberFormat(i18n.language, {
    style: 'unit',
    unit: 'day',
    unitDisplay: 'long',
  }).format(draft.remember / DAY)
  const summary = [
    sentence(draft),
    draft.remember > 0 ? t('policy.sentence.remember', { days }) : '',
    draft.remember > 0 && draft.rememberIdle > 0
      ? t('policy.sentence.rememberIdle', {
          idle: formatSpan(draft.rememberIdle, i18n.language),
        })
      : '',
    draft.sessions > 0
      ? t('policy.sentence.sessions', { max: draft.sessions })
      : '',
  ]
    .filter(Boolean)
    .join(' ')

  function submit(confirm: boolean) {
    save.mutate(
      { ...instanceInputOf(draft), confirm },
      {
        onSuccess: (result) => {
          setConflict(result.conflict ?? null)
          if (!result.conflict)
            toast.add({ title: t('policy.instance.saved'), type: 'success' })
        },
      },
    )
  }

  return (
    <form
      className="space-y-5 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (valid) submit(false)
      }}
    >
      <ProfileCards
        legend={t('policy.instance.question')}
        value={matchInstanceProfile(draft)}
        onSelect={(id) => setDraft(INSTANCE_PROFILES[id])}
        results={{
          relaxed: t('policy.profile.instanceRelaxed'),
          balanced: t('policy.profile.instanceBalanced'),
          strict: t('policy.profile.instanceStrict'),
        }}
      />
      <details
        className="@container/limits"
        open={details || !valid}
        onToggle={(e) => setDetails(e.currentTarget.open)}
      >
        <summary className="cursor-pointer text-sm font-medium">
          {t('policy.instance.details')}
        </summary>
        <div className="mt-4 grid gap-5 @3xl/limits:grid-cols-2">
          <DurationChips
            label={t('policy.instance.lifetime')}
            info={t('policy.instance.lifetimeInfo')}
            value={draft.lifetime}
            onChange={(value) => set({ lifetime: value })}
            presets={LIFETIME_PRESETS}
            range={LIFETIME_RANGE}
          />
          <DurationChips
            label={t('policy.idle')}
            info={t('policy.instance.idleInfo')}
            value={draft.idle}
            onChange={(value) => set({ idle: value })}
            presets={IDLE_PRESETS}
            range={IDLE_RANGE}
            offLabel={t('policy.form.off')}
          />
          <div className="space-y-2">
            <DurationChips
              label={t('policy.instance.remember')}
              info={t('policy.instance.rememberInfo')}
              value={draft.remember}
              onChange={(value) => set({ remember: value })}
              presets={REMEMBER_PRESETS}
              range={REMEMBER_RANGE}
              offLabel={t('policy.form.off')}
              units={['days']}
            />
            {rememberShort ? (
              <p role="alert" className="text-xs text-tone-danger">
                {t('policy.instance.rememberShort')}
              </p>
            ) : null}
          </div>
          {draft.remember > 0 ? (
            <DurationChips
              label={t('policy.instance.rememberIdle')}
              info={t('policy.instance.rememberIdleInfo')}
              value={draft.rememberIdle}
              onChange={(value) => set({ rememberIdle: value })}
              presets={KEPT_IDLE_PRESETS}
              range={IDLE_RANGE}
              offLabel={t('policy.form.off')}
            />
          ) : null}
          <SessionCap
            value={draft.sessions}
            onChange={(value) => set({ sessions: value })}
          />
          <DurationChips
            label={t('policy.instance.notice')}
            info={t('policy.instance.noticeInfo')}
            value={draft.notice}
            onChange={(value) => set({ notice: value })}
            presets={NOTICE_PRESETS}
            range={NOTICE_RANGE}
            units={['minutes']}
          />
        </div>
      </details>
      {save.error ? (
        <p role="alert" className="text-sm text-tone-danger">
          {save.error.message}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-element bg-(--glinr-surface-sunken) p-3">
        <p aria-live="polite" className="min-w-0 flex-1 text-sm">
          {valid ? summary : t('policy.form.fixFirst')}
        </p>
        <Button type="submit" disabled={!valid || !changed || save.isPending}>
          {t('policy.instance.save')}
        </Button>
      </div>
      <ConfirmDialog
        open={conflict !== null}
        onOpenChange={(open) => {
          if (!open) setConflict(null)
        }}
        title={t('policy.instance.confirmTitle')}
        consequences={[
          conflict?.reasons.includes('weakens')
            ? t('policy.instance.reasonWeakens')
            : '',
          conflict?.reasons.includes('ends_sessions')
            ? t('policy.instance.reasonEnds', {
                sessions: conflict.ends_sessions,
              })
            : '',
          conflict?.reasons.includes('ends_your_session')
            ? t('policy.instance.reasonOwn')
            : '',
        ].filter(Boolean)}
        confirmLabel={t('policy.instance.confirm')}
        pending={save.isPending}
        error={save.error?.message}
        onConfirm={() => submit(true)}
      />
    </form>
  )
}
