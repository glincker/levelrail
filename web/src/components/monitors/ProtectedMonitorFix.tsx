import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { latestFailure } from '@/lib/monitors'
import { apiRequest } from '../../lib/apiRequest'
import { monitorKeys, useMonitorResults } from '../../queries/monitors'
import type { Monitor, MonitorStatusRange } from '../../types/monitor'

interface Patch {
  headers?: Record<string, string>
  expect?: MonitorStatusRange[]
}

function basicAuth(user: string, password: string): string {
  const bytes = new TextEncoder().encode(`${user}:${password}`)
  return `Basic ${btoa(String.fromCharCode(...bytes))}`
}

/** Explains a monitor that is down with 401 and offers the two ways out. */
export function ProtectedMonitorFix({ monitor }: { monitor: Monitor }) {
  const { data } = useMonitorResults(monitor.id)
  if (latestFailure(data)?.code !== 401) return null
  return <Offer monitor={monitor} />
}

function Offer({ monitor }: { monitor: Monitor }) {
  const { t } = useTranslation('monitors')
  const queryClient = useQueryClient()
  const [adding, setAdding] = useState(false)
  const [user, setUser] = useState('')
  const [password, setPassword] = useState('')
  const save = useMutation({
    // gcTime 0 so the header carrying the password is not kept in the cache.
    gcTime: 0,
    mutationFn: (patch: Patch) =>
      apiRequest<Monitor>(
        `/api/v1/monitors/${encodeURIComponent(monitor.id)}`,
        {
          method: 'PATCH',
          body: patch,
          fallbackMessage: 'update monitor failed',
        },
      ),
    onSuccess: () => {
      setUser('')
      setPassword('')
      setAdding(false)
      void queryClient.invalidateQueries({ queryKey: monitorKeys.all })
    },
  })
  // Sending headers replaces every stored one, so other headers block the offer.
  const otherHeaders = (monitor.header_names ?? []).some(
    (name) => name.toLowerCase() !== 'authorization',
  )

  return (
    <div className="space-y-2 text-sm">
      <p>{t('protectedFix.body')}</p>
      {adding ? (
        <form
          className="space-y-2"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate({
              headers: { Authorization: basicAuth(user, password) },
            })
          }}
        >
          <Field>
            <FieldLabel htmlFor="monitor-auth-user">
              {t('protectedFix.user')}
            </FieldLabel>
            <Input
              id="monitor-auth-user"
              autoComplete="off"
              required
              value={user}
              onChange={(e) => {
                setUser(e.target.value)
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="monitor-auth-password">
              {t('protectedFix.password')}
            </FieldLabel>
            <Input
              id="monitor-auth-password"
              type="password"
              autoComplete="off"
              required
              value={password}
              onChange={(e) => {
                setPassword(e.target.value)
              }}
            />
          </Field>
          <Button type="submit" size="sm" disabled={save.isPending}>
            {t('protectedFix.save')}
          </Button>
        </form>
      ) : (
        <div className="flex flex-wrap gap-2">
          {otherHeaders ? null : (
            <Button
              type="button"
              size="sm"
              writeAction
              onClick={() => {
                setAdding(true)
              }}
            >
              {t('protectedFix.addPassword')}
            </Button>
          )}
          <Button
            type="button"
            size="sm"
            variant="outline"
            writeAction
            disabled={save.isPending}
            onClick={() => {
              save.mutate({
                expect: [
                  ...(monitor.expect ?? [{ min: 200, max: 399 }]),
                  { min: 401, max: 401 },
                ],
              })
            }}
          >
            {t('protectedFix.accept401')}
          </Button>
        </div>
      )}
      <p className="text-muted-foreground">{t('protectedFix.accept401Note')}</p>
      {save.isError ? (
        <p role="alert" className="text-destructive">
          {save.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: 7eff455839bc
