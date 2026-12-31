import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { DashboardTileIcon } from '@thesvg/ui-react'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import {
  useCreateWallboard,
  useRevokeWallboard,
  useWallboardLinks,
} from '../../queries/wallboard'

// Read-only board links for a screen on the wall.
export function WallboardCard() {
  const { t, i18n } = useTranslation('wallboard')
  const links = useWallboardLinks()
  const create = useCreateWallboard()
  const revoke = useRevokeWallboard()
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [revoking, setRevoking] = useState<{ id: string; name: string }>()
  if (!links.data) return null
  const fail = (err: Error) =>
    toast.add({ title: t('failed'), description: err.message, type: 'error' })

  return (
    <SettingsSection
      id="wallboard"
      icon={<DashboardTileIcon className="size-5" />}
      title={t('title')}
      info={t('description')}
      summary={t('count', { count: links.data.links.length })}
      keywords={t('keywords')}
    >
      <div className="space-y-3 p-4">
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            create.mutate(
              { name, days: 30 },
              {
                onSuccess: (link) => {
                  setUrl(`${window.location.origin}/wallboard#${link.token}`)
                  setName('')
                },
                onError: fail,
              },
            )
          }}
        >
          <Input
            aria-label={t('name')}
            placeholder={t('name')}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Button type="submit" size="sm" disabled={!name.trim()}>
            {t('create')}
          </Button>
        </form>
        {url ? (
          <p className="text-sm">
            {t('once')} <code className="break-all">{url}</code>
          </p>
        ) : null}
        <ul className="space-y-2 text-sm">
          {links.data.links.map((l) => (
            <li key={l.id} className="flex items-center gap-3">
              <span className="flex-1">
                {l.name}{' '}
                <span className="text-muted-foreground">
                  {t('expires', {
                    date: new Date(l.expires_at).toLocaleDateString(
                      i18n.language,
                    ),
                  })}
                </span>
              </span>
              <Button
                size="sm"
                variant="outline"
                onClick={() => setRevoking(l)}
              >
                {t('revoke')}
              </Button>
            </li>
          ))}
        </ul>
        <ConfirmDialog
          open={!!revoking}
          onOpenChange={(open) => {
            if (!open) setRevoking(undefined)
          }}
          title={t('revokeTitle', { name: revoking?.name ?? '' })}
          description={t('revokeBody')}
          confirmLabel={t('revoke')}
          tone="destructive"
          pending={revoke.isPending}
          onConfirm={() => {
            if (!revoking) return
            revoke.mutate(revoking.id, {
              onSuccess: () => setRevoking(undefined),
              onError: fail,
            })
          }}
        />
      </div>
    </SettingsSection>
  )
}

// ref: 3594260c661c
