import { useState, type FormEvent } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import type { AppDetail } from '../types/appDetail'
import { useUpdateApp } from '../queries/apps'
import { useRegistryCredentialsOptional } from '../queries/registryCredentials'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { RegistryLoginFix } from './diagnosis/RegistryLoginFix'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'

// A select item cannot carry an empty value; the newline keeps it apart from any real name.
const NO_LOGIN = '\n'

export function AppRegistryLoginCard({ app }: { app: AppDetail }) {
  const { t } = useTranslation('appRows')
  const updateApp = useUpdateApp(app.name, { inlineError: true })
  const logins = useRegistryCredentialsOptional()
  const current = app.registry_credential ?? ''
  const [picked, setPicked] = useState<string | null>(null)
  const selected = picked ?? current
  const dirty = selected !== current
  const unsavedGuard = useUnsavedGuard(dirty)

  const hosts = new Map(
    (logins.data ?? []).map((c) => [c.name, c.registry_host]),
  )
  // The attached login stays selectable when this user may not list it.
  if (current && !hosts.has(current)) hosts.set(current, '')
  const host = hosts.get(selected)
  const label = (name: string) => {
    const at = hosts.get(name)
    return at ? `${name} (${at})` : name
  }

  function onSubmit(e: FormEvent) {
    e.preventDefault()
    updateApp.mutate(
      { name: app.name, registry_credential: selected },
      {
        onSuccess: () => {
          setPicked(null)
          toast.add({ title: t('registryLogin.saved'), type: 'success' })
        },
      },
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <KeyGlassIcon className="size-5" />
          {t('registryLogin.title')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <form onSubmit={onSubmit} className="space-y-4">
          <Field>
            <FieldLabel htmlFor="app-registry-login">
              {t('registryLogin.label')}
            </FieldLabel>
            <Select
              value={selected || NO_LOGIN}
              onValueChange={(value) => {
                setPicked(value === NO_LOGIN ? '' : value)
              }}
            >
              <SelectTrigger id="app-registry-login" className="w-full">
                <SelectValue>
                  {selected ? label(selected) : t('registryLogin.none')}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NO_LOGIN}>
                  {t('registryLogin.none')}
                </SelectItem>
                {[...hosts.keys()].map((name) => (
                  <SelectItem key={name} value={name}>
                    {label(name)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {host ? (
              <FieldDescription>
                {t('registryLogin.hint', { host })}
              </FieldDescription>
            ) : null}
            {logins.isError ? (
              <FieldDescription>{t('registryLogin.unlisted')}</FieldDescription>
            ) : null}
            {logins.data?.length === 0 ? (
              <FieldDescription>{t('registryLogin.empty')}</FieldDescription>
            ) : null}
          </Field>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="submit"
              size="sm"
              disabled={!dirty || updateApp.isPending}
            >
              {updateApp.isPending
                ? t('registryLogin.saving')
                : t('registryLogin.save')}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              render={<Link to="/settings/registry-credentials" />}
            >
              {t('registryLogin.manage')}
            </Button>
          </div>
          {updateApp.isError ? (
            <Alert variant="destructive">
              <AlertDescription>{updateApp.error.message}</AlertDescription>
            </Alert>
          ) : null}
        </form>
        <div className="mt-2 empty:hidden">
          <RegistryLoginFix appName={app.name} image={app.image} />
        </div>
      </CardContent>
      {unsavedGuard}
    </Card>
  )
}

// ref: a1d5b2d9bfff
