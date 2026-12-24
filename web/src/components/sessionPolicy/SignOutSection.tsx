import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LogOutGlassIcon } from '@thesvg/ui-react'
import { SettingRow } from '@/components/settingsKit/SettingRow'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useLogout } from '@/queries/auth'
import { useRevokeOtherSessions } from '@/queries/securityCenter'
import {
  useRevokeAllSessions,
  type InstanceSessionPolicy,
} from '@/queries/sessionPolicy'

/** Ends sessions now: the caller's other ones, or everyone's. */
export function SignOutSection({
  policy,
}: {
  /** Absent on a server that cannot sign everyone out yet. */
  policy?: InstanceSessionPolicy
}) {
  const { t } = useTranslation('sso')
  const selfId = useId()
  const others = useRevokeOtherSessions()
  const everyone = useRevokeAllSessions()
  const logout = useLogout()
  const [asking, setAsking] = useState<'others' | 'everyone' | null>(null)
  const [includeSelf, setIncludeSelf] = useState(false)

  return (
    <>
      <SettingRow
        id="sign-out-others"
        label={t('policy.signOut.others')}
        hint={t('policy.signOut.othersHint')}
        control={
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setAsking('others')}
          >
            <LogOutGlassIcon size="1.4em" aria-hidden="true" />
            {t('policy.signOut.othersAction')}
          </Button>
        }
      />
      {policy ? (
        <SettingRow
          id="sign-out-everyone"
          label={t('policy.signOut.everyone')}
          hint={t('policy.signOut.everyoneHint', {
            sessions: policy.live_sessions,
            people: policy.live_people,
          })}
          control={
            <Button
              type="button"
              size="sm"
              variant="destructive"
              onClick={() => {
                setIncludeSelf(false)
                setAsking('everyone')
              }}
            >
              <LogOutGlassIcon size="1.4em" aria-hidden="true" />
              {t('policy.signOut.everyoneAction')}
            </Button>
          }
        />
      ) : null}
      <ConfirmDialog
        open={asking === 'others'}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        title={t('policy.signOut.othersTitle')}
        consequences={[t('policy.signOut.othersHint')]}
        confirmLabel={t('policy.signOut.othersAction')}
        pending={others.isPending}
        error={others.error?.message}
        onConfirm={() =>
          others.mutate('', {
            onSuccess: (result) => {
              setAsking(null)
              toast.add({
                title: t('policy.signOut.done', { sessions: result.revoked }),
                type: 'success',
              })
            },
          })
        }
      />
      <ConfirmDialog
        open={asking === 'everyone'}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        tone="destructive"
        title={t('policy.signOut.everyoneTitle')}
        consequences={[
          t('policy.signOut.everyoneHint', {
            sessions: policy?.live_sessions ?? 0,
            people: policy?.live_people ?? 0,
          }),
          t('policy.signOut.everyoneKeeps'),
        ]}
        confirmLabel={t('policy.signOut.everyoneAction')}
        pending={everyone.isPending}
        error={everyone.error?.message}
        onConfirm={() =>
          everyone.mutate(includeSelf, {
            onSuccess: (result) => {
              setAsking(null)
              if (includeSelf) {
                logout.mutate()
                return
              }
              toast.add({
                title:
                  result.failed > 0
                    ? t('policy.signOut.partial', { failed: result.failed })
                    : t('policy.signOut.done', { sessions: result.revoked }),
                type: result.failed > 0 ? 'error' : 'success',
              })
            },
          })
        }
      >
        <label htmlFor={selfId} className="flex items-center gap-2 text-sm">
          <Checkbox
            id={selfId}
            checked={includeSelf}
            onCheckedChange={(checked) => setIncludeSelf(checked)}
          />
          {t('policy.signOut.includeMe')}
        </label>
      </ConfirmDialog>
    </>
  )
}
