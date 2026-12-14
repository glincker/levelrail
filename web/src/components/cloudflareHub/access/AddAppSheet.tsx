import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import {
  useCreateAccessApp,
  type AccessIdp,
  type AccessPlan,
} from '../../../queries/cloudflareAccess'
import { AccessPlanView } from './AccessPlanView'
import { AccessRuleEditor } from './AccessRuleEditor'
import {
  accessErrorMessage,
  DEFAULT_SESSION,
  emptyRule,
  hostValid,
  ruleCount,
  sessionValid,
} from './accessModel'
import { SessionPicker } from './SessionPicker'

export function AddAppSheet({
  idps,
  onClose,
}: Readonly<{ idps: AccessIdp[]; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const create = useCreateAccessApp()
  const [domain, setDomain] = useState('')
  const [name, setName] = useState('')
  const [session, setSession] = useState(DEFAULT_SESSION)
  const [rule, setRule] = useState(emptyRule)
  const [plan, setPlan] = useState<AccessPlan | null>(null)
  const [error, setError] = useState('')
  const host = domain.trim().toLowerCase()
  const hostBad = host !== '' && !hostValid(host)
  const ready =
    host !== '' && !hostBad && ruleCount(rule) > 0 && sessionValid(session)
  const body = (dry_run: boolean) => ({
    domain: host,
    name: name.trim() || undefined,
    session_duration: session,
    rule,
    dry_run,
  })
  const touch = () => {
    setPlan(null)
    setError('')
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!ready) return
    setError('')
    const onError = (err: unknown) => setError(accessErrorMessage(err, t))
    if (!plan) {
      create.mutate(body(true), {
        onSuccess: (r) => setPlan(r as AccessPlan),
        onError,
      })
      return
    }
    create.mutate(body(false), {
      onSuccess: () => {
        toast.add({ type: 'success', title: t('access.created') })
        onClose()
      },
      onError,
    })
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('access.addTitle')}</SheetTitle>
          <SheetDescription>{t('access.addBody')}</SheetDescription>
        </SheetHeader>
        <form onSubmit={submit} className="grid gap-3 px-4 pb-4">
          <label className="grid gap-1 text-sm">
            {t('access.domain')}
            <Input
              value={domain}
              className="font-mono"
              placeholder="app.example.com" /* i18n-ignore */
              autoComplete="off"
              spellCheck={false}
              aria-invalid={hostBad}
              onChange={(e) => {
                setDomain(e.target.value)
                touch()
              }}
            />
          </label>
          {hostBad ? (
            <p className="text-xs text-destructive">{t('access.domainBad')}</p>
          ) : null}
          <label className="grid gap-1 text-sm">
            {t('access.name')}
            <Input
              value={name}
              placeholder={host}
              autoComplete="off"
              onChange={(e) => {
                setName(e.target.value)
                touch()
              }}
            />
          </label>
          <SessionPicker
            value={session}
            onChange={(v) => {
              setSession(v)
              touch()
            }}
          />
          <AccessRuleEditor
            rule={rule}
            idps={idps}
            onChange={(r) => {
              setRule(r)
              touch()
            }}
          />
          {ruleCount(rule) === 0 ? (
            <p className="text-xs text-muted-foreground">
              {t('access.ruleRequired')}
            </p>
          ) : null}
          {plan ? <AccessPlanView result={plan} /> : null}
          {error ? (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <SheetFooter className="flex-row justify-end p-0">
            <Button type="button" variant="ghost" onClick={onClose}>
              {t('cancel')}
            </Button>
            <Button type="submit" disabled={!ready || create.isPending}>
              {plan ? t('access.create') : t('r2.preview')}
            </Button>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  )
}

// ref: 88622b9ca190
