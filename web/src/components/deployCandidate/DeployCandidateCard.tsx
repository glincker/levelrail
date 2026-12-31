import { LoadError } from '@/components/LoadError'
import { useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useAbilities } from '../../hooks/useAbilities'
import { isPendingApproval } from '../../queries/deploys'
import {
  deployCandidateQueryOptions,
  useDiscardCandidate,
  usePromoteCandidate,
  type CandidateStatus,
  type DeployCandidate,
} from '../../queries/deployCandidate'
import { CanaryServicePicker } from '../CanaryServicePicker'
import { RelativeTime, StatusPill, type Tone } from '../kit'
import { StartCandidateDialog } from './StartCandidateDialog'

const TONE: Record<CandidateStatus, Tone> = {
  building: 'info',
  starting: 'info',
  ready: 'success',
  failed: 'danger',
  removing: 'neutral',
}

function versionOf(c: DeployCandidate): string {
  return c.commit_sha?.slice(0, 7) || c.ref || c.image || c.id
}

/** The version of an app on trial at a private address, or the way to start one. */
export function DeployCandidateCard({ appName }: { appName: string }) {
  const { t } = useTranslation('deployCandidate')
  const { can } = useAbilities()
  const candidate = useQuery(deployCandidateQueryOptions(appName))
  const { data } = candidate
  const [picked, setPicked] = useState<string | null>(null)
  const services = data?.services ?? []
  const own = services.some((s) => s.name === appName)
  const target =
    picked ??
    (own || data?.available || data?.candidate
      ? appName
      : (services.find((s) => s.active || !s.reason)?.name ?? appName))
  const reason = services.find((s) => s.name === target)?.reason
  const mayDeploy = can('deploy')
  if (candidate.isError && !data) {
    return (
      <LoadError
        error={candidate.error}
        onRetry={() => void candidate.refetch()}
      />
    )
  }
  if (!data) return null
  if (services.length < 2)
    return <CandidateCard key={target} appName={target} listedOn={appName} />
  // Nobody can start one and none is running: no dead card.
  if (!services.some((s) => s.active || (mayDeploy && !s.reason))) return null

  return (
    <CandidateCard
      key={target}
      appName={target}
      listedOn={appName}
      blockedReason={reason}
      picker={
        <CanaryServicePicker
          services={services}
          selected={target}
          onSelect={setPicked}
          text={{
            label: t('servicesLabel'),
            hint: t('servicesHint'),
            running: (service) => t('serviceOnTrial', { service }),
          }}
        />
      }
    />
  )
}

/** The trial of one app or service. With a picker it stays visible, so another service can be chosen. */
function CandidateCard({
  appName,
  listedOn,
  picker,
  blockedReason,
}: {
  appName: string
  /** The app whose page shows the card. */
  listedOn: string
  picker?: ReactNode
  blockedReason?: string
}) {
  const { t } = useTranslation('deployCandidate')
  const { can } = useAbilities()
  const { data } = useQuery(deployCandidateQueryOptions(appName))
  const promote = usePromoteCandidate(appName, listedOn)
  const discard = useDiscardCandidate(appName, listedOn)
  const [dialog, setDialog] = useState<'start' | 'promote' | 'discard' | null>(
    null,
  )
  const [waiting, setWaiting] = useState(false)
  const close = () => {
    setDialog(null)
  }
  const mayDeploy = can('deploy')
  if (!data && !picker) return null
  const c = data?.candidate
  const canStart =
    mayDeploy && data?.available === true && (!data.static || data.can_build)
  // Nothing to offer: an app that cannot have one should not carry a dead card.
  if (!c && !canStart && !picker) return null

  return (
    <Card>
      <CardContent className="flex flex-wrap items-center justify-between gap-3">
        {picker ? <div className="w-full">{picker}</div> : null}
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-sm font-medium text-foreground">
              {c ? t('onTrial', { version: versionOf(c) }) : t('title')}
            </h2>
            {c ? (
              <span role="status">
                <StatusPill
                  tone={TONE[c.status]}
                  label={t(`status.${c.status}`)}
                />
              </span>
            ) : null}
          </div>
          {c ? (
            <>
              <TruncatedText
                text={c.url}
                className="font-mono text-xs text-muted-foreground"
              />
              {c.reason ? (
                <p className="text-xs text-pretty text-destructive">
                  {c.reason}
                </p>
              ) : null}
              <p className="text-xs text-muted-foreground">
                {waiting ? t('waitingApproval') : t('visitorsStay')}{' '}
                {t('removed')} <RelativeTime at={c.expires_at} live />
              </p>
            </>
          ) : (
            <p className="text-xs text-pretty text-muted-foreground">
              {blockedReason
                ? t('serviceBlocked', { reason: blockedReason })
                : t('hint')}
            </p>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {c?.status === 'ready' ? (
            <Button
              variant="outline"
              size="sm"
              nativeButton={false}
              render={
                <a href={c.url} target="_blank" rel="noopener noreferrer" />
              }
            >
              <ExternalLinkGlassIcon
                className="size-5"
                data-icon="inline-start"
              />
              {t('open')}
            </Button>
          ) : null}
          {c && mayDeploy && c.status !== 'removing' ? (
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                discard.reset()
                setDialog('discard')
              }}
            >
              {t('discard')}
            </Button>
          ) : null}
          {c?.status === 'ready' && mayDeploy && !waiting ? (
            <Button
              size="sm"
              onClick={() => {
                promote.reset()
                setDialog('promote')
              }}
            >
              {t('makeLive')}
            </Button>
          ) : null}
          {canStart && (!c || c.status === 'failed') ? (
            <Button
              variant={c ? 'default' : 'outline'}
              size="sm"
              onClick={() => {
                setWaiting(false)
                setDialog('start')
              }}
            >
              {c ? t('tryAgain') : t('start')}
            </Button>
          ) : null}
        </div>
      </CardContent>
      {dialog === 'start' && data ? (
        <StartCandidateDialog
          appName={appName}
          listedOn={listedOn}
          canBuild={data.can_build}
          isStatic={data.static === true}
          hasHelpers={data.has_init_or_sidecars === true}
          notes={data.notes}
          onClose={close}
        />
      ) : null}
      <ConfirmDialog
        open={dialog === 'promote'}
        onOpenChange={close}
        title={t('promoteTitle', { name: appName })}
        description={t('promoteDescription')}
        confirmLabel={t('makeLive')}
        pending={promote.isPending}
        error={promote.error?.message}
        onConfirm={() => {
          promote.mutate(undefined, {
            onSuccess: (result) => {
              setWaiting(isPendingApproval(result))
              close()
            },
          })
        }}
      />
      <ConfirmDialog
        open={dialog === 'discard'}
        onOpenChange={close}
        tone="destructive"
        title={t('discardTitle')}
        description={t('discardDescription')}
        confirmLabel={t('discard')}
        pending={discard.isPending}
        error={discard.error?.message}
        onConfirm={() => {
          discard.mutate(undefined, { onSuccess: close })
        }}
      />
    </Card>
  )
}
