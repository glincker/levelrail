import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LockGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { HelpLink } from '@/components/HelpLink'
import { lockActorLabel } from '../../lib/emergencyActor'
import { formatAbsolute } from '../../lib/dateFormat'
import {
  useEmergencyLock,
  type EmergencyLockOutcome,
} from '../../queries/emergencyLock'
import { userListQueryOptions } from '../../queries/users'
import { EmergencyLockDialog, type EmergencyMode } from './EmergencyLockDialog'

type Notice =
  { kind: 'locked'; outcome: EmergencyLockOutcome } | { kind: 'unlocked' }

// Root only: the caller mounts it for roots, the server refuses everyone else.
export function EmergencyLockCard() {
  const { t } = useTranslation('emergencyLock')
  const lock = useEmergencyLock(true)
  const { data: users } = useQuery(userListQueryOptions())
  const [mode, setMode] = useState<EmergencyMode | null>(null)
  const [notice, setNotice] = useState<Notice | null>(null)
  const state = lock.data
  const locked = state?.locked === true
  const who = lockActorLabel(state?.locked_by, users, t('unknownActor'))

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LockGlassIcon aria-hidden className="size-5" />
          {t('card.title')}
        </CardTitle>
        <CardDescription>{t('card.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {lock.isError ? (
          <LoadError
            title={t('card.loadError')}
            error={lock.error}
            onRetry={() => void lock.refetch()}
          />
        ) : null}
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <p aria-live="polite" className="min-w-0 flex-1">
            {lock.isError
              ? null
              : locked && state?.locked_at
                ? t('lockedBy', {
                    who,
                    at: formatAbsolute(new Date(state.locked_at)),
                  })
                : t('card.stateOff')}
          </p>
          <Button
            variant={locked ? 'outline' : 'destructive'}
            size="sm"
            disabled={!state}
            onClick={() => {
              setNotice(null)
              setMode(locked ? 'unlock' : 'lock')
            }}
          >
            {locked ? t('card.unlock') : t('card.lock')}
          </Button>
          <HelpLink
            path="/emergency-access#emergency-lock"
            label={t('card.docs')}
            variant="inline"
          />
        </div>
        {locked && state?.reason ? (
          <p className="text-muted-foreground">
            {t('reason', { reason: state.reason })}
          </p>
        ) : null}
        {notice?.kind === 'locked' ? (
          <Alert
            variant={notice.outcome.partial ? 'warning' : 'success'}
            role="status"
          >
            {notice.outcome.partial ? (
              <TriangleAlertGlassIcon aria-hidden size="1.7em" />
            ) : null}
            <AlertDescription>
              {notice.outcome.partial
                ? t('card.resultPartial', {
                    sessionFailures:
                      notice.outcome.result.session_revoke_failures,
                    tokenFailures: notice.outcome.result.token_revoke_failures,
                  })
                : t('card.resultOk', {
                    sessions: notice.outcome.result.sessions_revoked,
                    tokens: notice.outcome.result.tokens_revoked,
                    kept: notice.outcome.result.internal_tokens_kept,
                  })}
            </AlertDescription>
          </Alert>
        ) : null}
        {notice?.kind === 'unlocked' ? (
          <Alert variant="info" role="status">
            <AlertDescription>{t('card.unlockedNote')}</AlertDescription>
          </Alert>
        ) : null}
      </CardContent>
      {mode ? (
        <EmergencyLockDialog
          mode={mode}
          open
          onOpenChange={(open) => {
            if (!open) setMode(null)
          }}
          onLocked={(outcome) => {
            setNotice({ kind: 'locked', outcome })
          }}
          onUnlocked={() => {
            setNotice({ kind: 'unlocked' })
          }}
        />
      ) : null}
    </Card>
  )
}
