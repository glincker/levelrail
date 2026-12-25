import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card, CardContent, CardTitle } from '@/components/ui/card'
import { GlassTile } from '@/components/ui/glass-tile'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { InfoTip } from '@/components/ui/info-tip'
import { InlineDisclosure } from '@/components/ui/inline-disclosure'
import { toast } from '@/components/ui/toast'
import { SettingsCardSkeleton } from '../settings/SettingsSkeletons'
import { RailRow } from './AccountCardStates'
import { StepUpDialog } from '../env/StepUpDialog'
import {
  AccountApiError,
  deleteCheckQueryOptions,
  useDeleteAccount,
  type DeleteBlocker,
} from '../../queries/accountSelf'

const STEP_UP_SCOPE = { action: 'manage', app: 'account-delete' } as const

function BlockerRow({ blocker }: { blocker: DeleteBlocker }) {
  const { t } = useTranslation('account')
  const teams = blocker.code === 'team_owner'
  return (
    <li className="flex items-center justify-between gap-3 py-2.5 text-sm">
      <span className="min-w-0">
        {t(`danger.blockers.${blocker.code}`, {
          name: blocker.resource_name || t('danger.teamUnnamed'),
        })}
      </span>
      <Link
        to={teams ? '/settings/teams' : '/settings/users'}
        className={buttonVariants({ variant: 'outline', size: 'sm' })}
      >
        {teams ? t('danger.fixTeams') : t('danger.fixUsers')}
      </Link>
    </li>
  )
}

export function DangerZoneCard() {
  const { t } = useTranslation('account')
  const check = useQuery(deleteCheckQueryOptions())
  const del = useDeleteAccount()
  const [stepUp, setStepUp] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const email = check.data?.email ?? ''

  const remove = () => {
    setError(null)
    del.mutate(
      { confirm: email },
      {
        onSuccess: () => {
          toast.add({ title: t('danger.deleted'), type: 'success' })
          window.location.assign('/login')
        },
        onError: (e) => {
          if (e.code === 'step_up_required') {
            setConfirming(false)
            setStepUp(true)
            return
          }
          if (e.status === 409) {
            setConfirming(false)
            void check.refetch()
            return
          }
          setError(
            e.code === 'confirmation_mismatch'
              ? t('danger.mismatch')
              : e instanceof AccountApiError
                ? e.message
                : t('danger.deleteFailed'),
          )
        },
      },
    )
  }

  if (check.isPending) return <SettingsCardSkeleton rows={1} />

  return (
    <Card>
      <CardContent className="-my-2">
        <RailRow
          icon={
            <GlassTile size="sm" tone="danger">
              <TriangleAlertGlassIcon />
            </GlassTile>
          }
          title={
            <CardTitle className="text-tone-danger">
              {t('danger.title')}
            </CardTitle>
          }
          info={
            check.data?.can_delete ? null : (
              <InfoTip label={t('danger.title')}>
                {t('danger.description')}
              </InfoTip>
            )
          }
          hint={check.data?.can_delete ? t('danger.description') : null}
          control={
            check.data?.can_delete ? (
              <Button
                type="button"
                variant="destructive"
                size="sm"
                onClick={() => setStepUp(true)}
              >
                {t('danger.delete')}
              </Button>
            ) : null
          }
        >
          {check.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription className="flex items-center justify-between gap-3">
                <span>{t('danger.checkFailed')}</span>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => void check.refetch()}
                >
                  {t('common.retry')}
                </Button>
              </AlertDescription>
            </Alert>
          ) : check.data.can_delete ? null : (
            <InlineDisclosure summary={t('danger.blockedTitle')}>
              <p className="text-sm">{t('danger.blockedIntro')}</p>
              <ul className="divide-y divide-border">
                {check.data.blockers.map((b) => (
                  <BlockerRow
                    key={`${b.code}:${b.resource_id ?? ''}`}
                    blocker={b}
                  />
                ))}
              </ul>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={check.isFetching}
                onClick={() => void check.refetch()}
              >
                {t('danger.recheck')}
              </Button>
            </InlineDisclosure>
          )}
        </RailRow>
      </CardContent>
      <StepUpDialog
        scope={stepUp ? STEP_UP_SCOPE : null}
        description={t('danger.dialogDescription')}
        onCancel={() => setStepUp(false)}
        onVerified={() => {
          setStepUp(false)
          setConfirming(true)
        }}
      />
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        tone="destructive"
        title={t('danger.dialogTitle')}
        description={t('danger.dialogDescription')}
        consequences={[
          t('danger.consequenceTokens'),
          t('danger.consequenceSessions'),
          t('danger.consequenceExport'),
        ]}
        requireTyped={email}
        confirmLabel={t('danger.confirm')}
        pendingLabel={t('danger.pending')}
        pending={del.isPending}
        error={error}
        onConfirm={remove}
      />
    </Card>
  )
}
