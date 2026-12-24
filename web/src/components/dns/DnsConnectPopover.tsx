import { useState, type FormEvent, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  cloudflareDnsSettingsQueryOptions,
  useUpdateCloudflareDnsSettings,
} from '@/queries/cloudflareDns'
import {
  useAddCloudflareAccount,
  useCloudflareAccounts,
} from '@/queries/cloudflareAccounts'
import { grantsMeQueryOptions } from '@/queries/cloudflareGrants'

/** Pastes a scoped token once through the existing settings route; the token is cleared on submit and never shown back. */
export function DnsConnectPopover({
  provider,
  label,
  children,
  variant = 'default',
  size = 'sm',
}: {
  provider: string
  label: string
  children: ReactNode
  variant?: 'default' | 'outline' | 'ghost'
  size?: 'sm' | 'xs'
}) {
  const { t } = useTranslation('dnsSetup')
  const qc = useQueryClient()
  const save = useUpdateCloudflareDnsSettings()
  const [open, setOpen] = useState(false)
  const [token, setToken] = useState('')
  const [failed, setFailed] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const supported = provider === 'cloudflare'
  const stored = useQuery({
    ...cloudflareDnsSettingsQueryOptions(),
    enabled: open && supported,
  })
  // One token is stored; when that cannot be read, confirm to be safe.
  const replaces = stored.isError || Boolean(stored.data?.has_token)
  const me = useQuery({
    ...grantsMeQueryOptions(),
    enabled: open && supported,
  })
  const isRoot = me.data?.root === true
  const accounts = useCloudflareAccounts(open && supported && isRoot)
  const add = useAddCloudflareAccount()
  // Root gets another account instead of an overwrite once any token is connected.
  const adds = isRoot && (replaces || Boolean(accounts.data?.accounts.length))
  const loading = stored.isLoading || me.isLoading || accounts.isLoading
  const busy = save.isPending || add.isPending

  const send = () => {
    const value = token.trim()
    if (!value) return
    setToken('')
    setFailed(false)
    save.mutate(
      { enabled: true, token: value },
      {
        onSuccess: () => {
          setOpen(false)
          for (const key of ['dns-setup', 'dns-zone-lookup', 'cloudflare'])
            void qc.invalidateQueries({ queryKey: [key] })
        },
        onError: () => setFailed(true),
      },
    )
  }

  const addAccount = () => {
    const value = token.trim()
    setToken('')
    setFailed(false)
    add.mutate({ name: '', token: value }, { onSuccess: () => setOpen(false) })
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!token.trim() || loading || busy) return
    if (adds) addAccount()
    else if (replaces) setConfirming(true)
    else send()
  }

  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger render={<Button size={size} variant={variant} />}>
          {children}
        </PopoverTrigger>
        <PopoverContent align="start" className="w-80 space-y-2">
          {supported ? (
            <form onSubmit={submit} className="space-y-2">
              <p className="text-xs text-muted-foreground">
                {t('connect.permissions', { provider: label })}
              </p>
              <Label htmlFor="dns-token" className="text-xs">
                {t('connect.tokenLabel', { provider: label })}
              </Label>
              <Input
                id="dns-token"
                type="password"
                autoComplete="off"
                spellCheck={false}
                value={token}
                onChange={(e) => setToken(e.target.value)}
              />
              {adds ? (
                <p className="text-xs text-muted-foreground">
                  {t('connect.addNote')}{' '}
                  {replaces ? t('connect.storedFirst') : null}
                </p>
              ) : replaces ? (
                <p className="text-xs text-tone-warning">
                  {t('connect.replaceWarning')}
                </p>
              ) : null}
              {add.error && (
                <p role="alert" className="text-xs text-tone-danger">
                  {add.error.message}
                </p>
              )}
              {failed && (
                <p role="alert" className="text-xs text-tone-danger">
                  {t('connect.failed')}
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                <Button
                  type="submit"
                  size="sm"
                  disabled={!token.trim() || busy || loading}
                >
                  {busy
                    ? t('connect.saving')
                    : adds
                      ? t('connect.addAccount')
                      : replaces
                        ? t('connect.replace')
                        : t('connect.save')}
                </Button>
                {adds && replaces ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    disabled={!token.trim() || busy || loading}
                    onClick={() => setConfirming(true)}
                  >
                    {t('connect.replace')}
                  </Button>
                ) : null}
              </div>
            </form>
          ) : (
            <p className="text-xs text-muted-foreground">
              {t('connect.useSettings', { provider: label })}
            </p>
          )}
        </PopoverContent>
      </Popover>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('connect.replaceTitle')}
        consequences={[t('connect.replaceWarning')]}
        confirmLabel={t('connect.replace')}
        tone="destructive"
        onConfirm={() => {
          setConfirming(false)
          setOpen(true)
          send()
        }}
      />
    </>
  )
}
