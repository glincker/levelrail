import { useState, type SubmitEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { PencilGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { toast, toastAction } from '@/components/ui/toast'
import {
  useTestRegistryCredential,
  useUpdateRegistryCredential,
} from '../queries/registryCredentials'
import type { RegistryCredential } from '../types/registryCredential'
import { ProbeCredentialButton } from './registry/ProbeCredentialButton'
import { RedeployAfterLogin } from './registry/RedeployAfterLogin'

function initialValues(c: RegistryCredential) {
  return {
    name: c.name,
    registry_host: c.registry_host,
    username: c.username,
    password: '',
  }
}

export function UpdateRegistryCredentialDialog({
  credential,
}: {
  credential: RegistryCredential
}) {
  const { t } = useTranslation(['settings', 'registryCredentials'])
  const [redeployOpen, setRedeployOpen] = useState(false)
  const [open, setOpen] = useState(false)
  const [values, setValues] = useState(() => initialValues(credential))
  const update = useUpdateRegistryCredential()
  const test = useTestRegistryCredential()
  const complete =
    values.name.trim() !== '' &&
    values.registry_host.trim() !== '' &&
    values.username.trim() !== ''

  function change(next: boolean) {
    setOpen(next)
    // Reset on both edges so a typed password never outlives the dialog.
    setValues(initialValues(credential))
    update.reset()
  }

  function runTest(name: string) {
    test.mutate(credential.id, {
      onSuccess: () => {
        toast.add({
          title: t('registryPage.table.testOk', { name }),
          type: 'success',
          actionProps: toastAction(
            t('registryCredentials:redeploy.toastAction'),
            () => setRedeployOpen(true),
          ),
        })
      },
      onError: (error) => {
        toast.add({
          title: t('registryPage.table.testFailed', { name }),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  function submit(e: SubmitEvent<HTMLFormElement>) {
    e.preventDefault()
    e.stopPropagation()
    const name = values.name.trim()
    update.mutate(
      {
        id: credential.id,
        name,
        registry_host: values.registry_host.trim(),
        username: values.username.trim(),
        password: values.password || undefined,
        expires_at: credential.expires_at,
      },
      {
        onSuccess: () => {
          change(false)
          toast.add({
            title: t('registryPage.update.saved', { name }),
            type: 'success',
          })
          runTest(name)
        },
      },
    )
  }

  const field = (key: keyof typeof values, label: string) => (
    <Field>
      <FieldLabel htmlFor={`registry-${credential.id}-${key}`}>
        {label}
      </FieldLabel>
      <Input
        id={`registry-${credential.id}-${key}`}
        type={key === 'password' ? 'password' : 'text'}
        autoComplete={key === 'password' ? 'new-password' : 'off'}
        autoCapitalize="off"
        spellCheck={false}
        value={values[key]}
        onChange={(e) => {
          setValues({ ...values, [key]: e.target.value })
        }}
      />
      {key === 'password' ? (
        <FieldDescription>
          {t('registryPage.update.passwordHint')}
        </FieldDescription>
      ) : null}
    </Field>
  )

  return (
    <>
      <RedeployAfterLogin
        credentialId={credential.id}
        open={redeployOpen}
        onOpenChange={setRedeployOpen}
      />
      <ModalShell
        open={open}
        onOpenChange={change}
        size="sm"
        trigger={
          <DialogTrigger render={<Button variant="outline" size="sm" />}>
            <PencilGlassIcon className="size-5" aria-hidden="true" />
            {t('registryPage.update.action')}
          </DialogTrigger>
        }
        focusBody
      >
        <ModalHeader>
          <DialogTitle>
            {t('registryPage.update.title', { name: credential.name })}
          </DialogTitle>
          <DialogDescription>
            {t('registryPage.update.description')}
          </DialogDescription>
        </ModalHeader>
        <form onSubmit={submit} className="grid gap-3">
          <div className="grid gap-3 sm:grid-cols-2">
            {field('name', t('registryPage.table.name'))}
            {field('username', t('registryPage.table.username'))}
          </div>
          {field('registry_host', t('registryPage.table.host'))}
          {field('password', t('registryPage.update.password'))}
          {values.password ? (
            <ProbeCredentialButton
              host={values.registry_host}
              username={values.username}
              password={values.password}
            />
          ) : null}
          {update.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{update.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                change(false)
              }}
            >
              {t('registryPage.update.cancel')}
            </Button>
            <Button type="submit" disabled={update.isPending || !complete}>
              {update.isPending
                ? t('registryPage.update.saving')
                : t('registryPage.update.save')}
            </Button>
          </ModalFooter>
        </form>
      </ModalShell>
    </>
  )
}

// ref: 1b59398546b8
