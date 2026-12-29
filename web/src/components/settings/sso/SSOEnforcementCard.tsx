import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShieldAlertGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import type { SSOSettings } from '@/queries/sso'
import {
  samlConnectionsQueryOptions,
  SSOLockoutError,
  useBindSAMLIdentity,
  useSetSSOEnforce,
} from '@/queries/sso'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { SSOBlock } from './SSOBlock'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'

/** SSOEnforcementCard toggles "SSO required"; root keeps the password path. */
export function SSOEnforcementCard({
  settings,
  embedded = false,
}: {
  settings: SSOSettings
  embedded?: boolean
}) {
  const { t } = useTranslation('sso')
  const enforce = useSetSSOEnforce()
  const [bound, setBound] = useState<string[]>([])
  const [binding, setBinding] = useState<string | null>(null)
  const lockout =
    enforce.error instanceof SSOLockoutError ? enforce.error : null
  const stranded = lockout?.accounts.filter((a) => !bound.includes(a)) ?? []
  return (
    <SSOBlock
      embedded={embedded}
      title={t('enforce.title')}
      description={t('enforce.description')}
      error={enforce.isError && !lockout ? enforce.error.message : undefined}
    >
      <Field>
        <div className="flex items-center justify-between gap-3">
          <FieldLabel htmlFor="sso-enforce" className="font-normal">
            {t('enforce.label')}
          </FieldLabel>
          <Switch
            id="sso-enforce"
            checked={settings.enforce_sso}
            disabled={enforce.isPending}
            onCheckedChange={(on) => {
              setBound([])
              enforce.mutate(on, {
                onSuccess: () =>
                  toast.add({
                    title: on ? t('enforce.on') : t('enforce.off'),
                    type: 'success',
                  }),
              })
            }}
          />
        </div>
      </Field>
      {lockout ? (
        <Alert variant="destructive" role="alert">
          <TriangleAlertGlassIcon
            className="text-tone-warning"
            size="1.4em"
            aria-hidden="true"
          />
          <AlertTitle>{t('enforce.locked.title')}</AlertTitle>
          <AlertDescription className="space-y-2">
            <p>
              {t(
                stranded.length > 0
                  ? 'enforce.locked.next'
                  : 'enforce.locked.done',
              )}
            </p>
            <ul className="divide-y divide-border">
              {stranded.map((email) => (
                <li
                  key={email}
                  className="flex flex-wrap items-center justify-between gap-2 py-1"
                >
                  <span className="min-w-0 wrap-anywhere">{email}</span>
                  {lockout.bindable?.includes(email) === false ? null : (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      aria-label={t('enforce.locked.bindLabel', { email })}
                      onClick={() => setBinding(email)}
                    >
                      {t('enforce.locked.bind')}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      ) : null}
      {binding ? (
        <BindNameIDModal
          email={binding}
          onClose={() => setBinding(null)}
          onBound={() => {
            setBound((b) => [...b, binding])
            setBinding(null)
          }}
        />
      ) : null}
      <Alert>
        <ShieldAlertGlassIcon size="1.4em" />
        <AlertDescription>{t('enforce.breakGlass')}</AlertDescription>
      </Alert>
    </SSOBlock>
  )
}

/** Root binds the NameID an identity provider sends to an account with no other sign-in. */
function BindNameIDModal({
  email,
  onClose,
  onBound,
}: {
  email: string
  onClose: () => void
  onBound: () => void
}) {
  const { t } = useTranslation('sso')
  const connections = useQuery(samlConnectionsQueryOptions())
  const bind = useBindSAMLIdentity()
  const [chosen, setChosen] = useState('')
  const [nameId, setNameId] = useState('')
  const usable = (connections.data ?? []).filter((c) => c.configured)
  const connectionId = chosen || usable[0]?.id || ''
  const submit = (e: FormEvent) => {
    e.preventDefault()
    bind.mutate(
      { connectionId, email, nameId },
      {
        onSuccess: () => {
          toast.add({
            title: t('enforce.locked.bound', { email }),
            type: 'success',
          })
          onBound()
        },
      },
    )
  }
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      focusBody
      title={t('enforce.locked.modalTitle')}
      subtitle={email}
    >
      <form className="space-y-4" onSubmit={submit}>
        <Field>
          <FieldLabel htmlFor="sso-bind-connection">
            {t('enforce.locked.connection')}
          </FieldLabel>
          <NativeSelect
            id="sso-bind-connection"
            value={connectionId}
            onChange={(e) => setChosen(e.target.value)}
          >
            {usable.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </NativeSelect>
        </Field>
        <Field>
          <FieldLabel htmlFor="sso-bind-nameid">
            {t('enforce.locked.nameId')}
          </FieldLabel>
          <Input
            id="sso-bind-nameid"
            required
            autoComplete="off"
            spellCheck={false}
            value={nameId}
            onChange={(e) => setNameId(e.target.value)}
          />
          <FieldDescription>{t('enforce.locked.nameIdHelp')}</FieldDescription>
        </Field>
        {bind.isError ? (
          <p role="alert" className="text-xs text-tone-danger">
            {bind.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('enforce.locked.cancel')}
          </Button>
          <Button
            type="submit"
            disabled={bind.isPending || !connectionId || !nameId.trim()}
          >
            {t('enforce.locked.bind')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}
