import { useState } from 'react'
import { CopyGlassIcon, ShareGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { toast } from '@/components/ui/toast'
import {
  useCreateDeployLogShare,
  useDeployLogShares,
  useRevokeDeployLogShare,
} from '../../queries/deployLogShares'
import { useDeployDetailT } from './useDeployDetailT'
import { formatDateTime } from '@/lib/formatDate'

const TTL_CHOICES = [
  { value: '15m', seconds: 900 },
  { value: '1h', seconds: 3600 },
  { value: '6h', seconds: 21600 },
  { value: '24h', seconds: 86400 },
  { value: '168h', seconds: 604800 },
]
const DEFAULT_TTL = '1h'

/** DeployLogShare makes and revokes read-only links to one deploy log; hidden while the setting is off. */
export function DeployLogShare({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useDeployDetailT()
  const shares = useDeployLogShares(appName)
  const create = useCreateDeployLogShare(appName, deployId)
  const revoke = useRevokeDeployLogShare(appName)
  const [ttl, setTtl] = useState(DEFAULT_TTL)
  const [link, setLink] = useState('')
  const [error, setError] = useState('')

  if (!shares.data?.enabled) return null
  const choices = TTL_CHOICES.filter(
    (c) => c.seconds <= shares.data.max_ttl_seconds,
  )
  const mine = shares.data.shares.filter((s) => s.deploy_id === deployId)

  const make = () => {
    setError('')
    create.mutate(ttl, {
      onSuccess: (made) => {
        setLink(made.url)
      },
      onError: (e) => {
        setError(e.message)
      },
    })
  }
  const copy = () => {
    void navigator.clipboard
      .writeText(link)
      .catch(() => toast.add({ title: t('share.copyFailed'), type: 'error' }))
  }

  return (
    <Popover>
      <PopoverTrigger
        render={<Button type="button" variant="outline" size="sm" />}
      >
        <ShareGlassIcon className="size-5" aria-hidden="true" />
        {t('share.button')}
      </PopoverTrigger>
      <PopoverContent align="end" className="w-96">
        <p className="text-sm text-muted-foreground">{t('share.hint')}</p>
        <div className="flex items-center gap-2">
          <NativeSelect
            aria-label={t('share.ttl')}
            value={ttl}
            onChange={(e) => {
              setTtl(e.target.value)
            }}
          >
            {choices.map((c) => (
              <option key={c.value} value={c.value}>
                {c.value}
              </option>
            ))}
          </NativeSelect>
          <Button
            type="button"
            size="sm"
            onClick={make}
            disabled={create.isPending}
          >
            {t('share.create')}
          </Button>
        </div>
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : null}
        {link ? (
          <div className="space-y-1">
            <div className="flex items-center gap-2">
              <Input readOnly value={link} aria-label={t('share.link')} />
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={copy}
                aria-label={t('share.copy')}
              >
                <CopyGlassIcon size="1.4em" aria-hidden="true" />
              </Button>
            </div>
            <p className="text-xs text-muted-foreground">
              {t('share.shownOnce')}
            </p>
          </div>
        ) : null}
        {mine.length > 0 ? (
          <ul className="space-y-1">
            {mine.map((s) => (
              <li
                key={s.id}
                className="flex items-center justify-between gap-2 text-sm"
              >
                <span className="text-muted-foreground">
                  {t('share.row', {
                    expires: formatDateTime(new Date(s.expires_at)),
                    views: s.view_count,
                  })}
                </span>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => {
                    revoke.mutate(s.id)
                  }}
                  disabled={revoke.isPending}
                >
                  <XGlassIcon size="1.2em" aria-hidden="true" />
                  {t('share.revoke')}
                </Button>
              </li>
            ))}
          </ul>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

// ref: 4f80ea90d50d
