import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { RelativeTime } from '../kit/RelativeTime'
import {
  normalizeAgentCode,
  useAgentSignInReview,
  useDecideAgentSignIn,
  type AgentSignInReview,
} from '../../queries/agentSignIn'
import type { Ability } from '../../types/token'

const LIFETIME_CHOICES = [1, 7, 30, 90] as const

function ReviewForm({
  code,
  review,
  onDone,
}: Readonly<{
  code: string
  review: AgentSignInReview
  onDone: (approved: boolean) => void
}>) {
  const { t } = useTranslation('agentIdentities')
  const decide = useDecideAgentSignIn()
  const req = review.request
  // Nothing is preselected beyond read: the approver opts in to every wider ability.
  const [abilities, setAbilities] = useState<Ability[]>(
    review.grantable_abilities.includes('read') ? ['read'] : [],
  )
  const [days, setDays] = useState(review.default_days)
  const choices = [
    ...new Set([...LIFETIME_CHOICES, review.default_days]),
  ].filter((d) => d <= review.max_days)

  const submit = (approve: boolean) => (e?: FormEvent) => {
    e?.preventDefault()
    decide.mutate(
      { code, approve, abilities, expires_in_days: days },
      {
        onSuccess: () => {
          onDone(approve)
        },
      },
    )
  }

  return (
    <form onSubmit={submit(true)} className="space-y-4">
      <dl className="grid gap-x-4 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
        <dt className="text-muted-foreground">{t('signIn.agent')}</dt>
        <dd className="font-medium break-all">{req.name}</dd>
        <dt className="text-muted-foreground">{t('signIn.client')}</dt>
        <dd>
          {t(`client.${req.client_kind}`, { defaultValue: req.client_kind })}{' '}
          <Badge variant="muted">{t('signIn.selfDeclared')}</Badge>
        </dd>
        {req.description ? (
          <>
            <dt className="text-muted-foreground">{t('signIn.purpose')}</dt>
            <dd className="break-words">{req.description}</dd>
          </>
        ) : null}
        <dt className="text-muted-foreground">{t('signIn.from')}</dt>
        <dd className="break-all">
          {req.requester_ip}{' '}
          <span className="text-muted-foreground">{req.user_agent}</span>
        </dd>
        <dt className="text-muted-foreground">{t('signIn.asked')}</dt>
        <dd>
          {req.requested_abilities.length > 0
            ? req.requested_abilities.join(', ')
            : t('signIn.askedNothing')}
        </dd>
        <dt className="text-muted-foreground">{t('signIn.codeExpires')}</dt>
        <dd>
          <RelativeTime at={req.expires_at} live />
        </dd>
      </dl>
      {req.ip_mismatch ? (
        <Alert variant="warning">
          <AlertDescription>{t('signIn.otherNetwork')}</AlertDescription>
        </Alert>
      ) : null}
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{t('create.abilities')}</legend>
        <div className="flex flex-wrap gap-x-4 gap-y-2">
          {review.grantable_abilities.map((a) => (
            <label key={a} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={abilities.includes(a)}
                onCheckedChange={(next) => {
                  setAbilities((prev) =>
                    next ? [...prev, a] : prev.filter((x) => x !== a),
                  )
                }}
              />
              <code>{a}</code>
            </label>
          ))}
        </div>
        <p className="text-xs text-muted-foreground">{t('signIn.ceiling')}</p>
      </fieldset>
      <div className="flex flex-col gap-1 sm:w-48">
        <Label htmlFor="agent-sign-in-days">{t('create.lifetime')}</Label>
        <NativeSelect
          id="agent-sign-in-days"
          value={String(days)}
          onChange={(e) => {
            setDays(Number(e.target.value))
          }}
        >
          {choices.map((d) => (
            <option key={d} value={d}>
              {t('create.days', { count: d })}
            </option>
          ))}
        </NativeSelect>
      </div>
      {decide.error ? (
        <Alert variant="destructive">
          <AlertDescription>{decide.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button
          type="submit"
          disabled={decide.isPending || abilities.length === 0}
        >
          {t('signIn.approve')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={decide.isPending}
          onClick={() => {
            submit(false)()
          }}
        >
          {t('signIn.deny')}
        </Button>
      </div>
    </form>
  )
}

/** Lets a signed-in person check an AI agent's sign-in code and approve or deny it. */
export function AgentSignInApproval({
  initialCode = '',
}: Readonly<{ initialCode?: string }>) {
  const { t } = useTranslation('agentIdentities')
  const [typed, setTyped] = useState(initialCode)
  const [code, setCode] = useState(
    normalizeAgentCode(initialCode).length === 8 ? initialCode : '',
  )
  const [done, setDone] = useState<'approved' | 'denied' | null>(null)
  const review = useAgentSignInReview(code)

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('signIn.title')}</CardTitle>
        <CardDescription>{t('signIn.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {done ? (
          <Alert variant={done === 'approved' ? 'success' : 'default'}>
            <AlertDescription>
              {done === 'approved' ? t('signIn.approved') : t('signIn.denied')}
            </AlertDescription>
          </Alert>
        ) : (
          <>
            <form
              className="flex flex-wrap items-end gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                setCode(typed)
              }}
            >
              <div className="flex flex-col gap-1">
                <Label htmlFor="agent-sign-in-code">{t('signIn.code')}</Label>
                <Input
                  id="agent-sign-in-code"
                  className="w-40 font-mono uppercase"
                  autoComplete="off"
                  maxLength={9}
                  value={typed}
                  onChange={(e) => {
                    setTyped(e.target.value)
                  }}
                />
              </div>
              <Button
                type="submit"
                variant="outline"
                disabled={normalizeAgentCode(typed).length !== 8}
              >
                {t('signIn.check')}
              </Button>
            </form>
            {review.error ? (
              <Alert variant="destructive">
                <AlertDescription>{review.error.message}</AlertDescription>
              </Alert>
            ) : null}
            {review.data ? (
              <ReviewForm
                key={code}
                code={code}
                review={review.data}
                onDone={(approved) => {
                  setDone(approved ? 'approved' : 'denied')
                }}
              />
            ) : null}
          </>
        )}
      </CardContent>
    </Card>
  )
}

// ref: 19cb95f28909
