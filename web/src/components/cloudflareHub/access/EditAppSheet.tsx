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
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  isAccessUnmanaged,
  usePatchAccessApp,
  type AccessApp,
  type AccessIdp,
  type AccessPlan,
} from '../../../queries/cloudflareAccess'
import { AccessPlanView } from './AccessPlanView'
import { AccessRuleEditor } from './AccessRuleEditor'
import {
  accessErrorMessage,
  appEveryone,
  appRule,
  ruleCount,
  sameRule,
  sessionValid,
} from './accessModel'
import { SessionPicker } from './SessionPicker'

export function EditAppSheet({
  app,
  idps,
  onClose,
}: Readonly<{ app: AccessApp; idps: AccessIdp[]; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  const patch = usePatchAccessApp()
  const start = appRule(app)
  const [name, setName] = useState(app.name)
  const [session, setSession] = useState(app.session_duration)
  const [rule, setRule] = useState(start)
  const [force, setForce] = useState(false)
  const [unmanaged, setUnmanaged] = useState(false)
  const [plan, setPlan] = useState<AccessPlan | null>(null)
  const [error, setError] = useState('')
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(accessErrorMessage(e, t)),
  )
  const ruleChanged = !sameRule(rule, start)
  // Dropping every entry would leave the app open; the server rejects an empty rule.
  const ready =
    (sessionValid(session) || session === app.session_duration) &&
    (!ruleChanged || ruleCount(rule) > 0)
  const body = (dry_run: boolean, withForce = force) => ({
    id: app.id,
    name: name.trim() !== app.name ? name.trim() : undefined,
    session_duration: session !== app.session_duration ? session : undefined,
    rule: ruleChanged ? rule : undefined,
    force: withForce || undefined,
    dry_run,
  })
  const touch = () => {
    setPlan(null)
    setError('')
  }
  const preview = (withForce = force) => {
    setError('')
    patch.mutate(body(true, withForce), {
      onSuccess: (r) => {
        setUnmanaged(false)
        setPlan(r as AccessPlan)
      },
      onError: (err) => {
        if (isAccessUnmanaged(err)) setUnmanaged(true)
        else setError(accessErrorMessage(err, t))
      },
    })
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (ready && !plan) preview()
  }
  const apply = () => {
    setError('')
    void stepUp.run(async () => {
      await patch.mutateAsync(body(false))
      toast.add({ type: 'success', title: t('access.updated') })
      onClose()
    }, plan?.step_up?.reason)
  }
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-md">
        <SheetHeader>
          <SheetTitle>{t('access.editTitle')}</SheetTitle>
          <SheetDescription>{app.domain}</SheetDescription>
        </SheetHeader>
        <form onSubmit={submit} className="grid gap-3 px-4 pb-4">
          <label className="grid gap-1 text-sm">
            {t('access.name')}
            <Input
              value={name}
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
          {appEveryone(app) ? (
            <p className="text-xs text-tone-warning">
              {t('access.everyoneNote')}
            </p>
          ) : null}
          <AccessRuleEditor
            rule={rule}
            idps={idps}
            onChange={(r) => {
              setRule(r)
              touch()
            }}
          />
          {unmanaged ? (
            <div role="alert" className="grid gap-2 text-sm">
              <p>{t('access.err.unmanaged')}</p>
              <Button
                type="button"
                size="sm"
                variant="outline"
                className="w-fit"
                onClick={() => {
                  setForce(true)
                  preview(true)
                }}
              >
                {t('access.editAnyway')}
              </Button>
            </div>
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
            {plan ? (
              <Button
                type="button"
                variant={plan.plan.widens ? 'destructive' : 'default'}
                disabled={patch.isPending}
                onClick={apply}
              >
                {t('access.apply')}
              </Button>
            ) : (
              <Button type="submit" disabled={!ready || patch.isPending}>
                {t('r2.preview')}
              </Button>
            )}
          </SheetFooter>
        </form>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: d15fb4c436b3
