import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { OptionSelect } from '@/components/ui/option-select'
import { copyText } from '@/lib/clipboard'
import { formatDateTime } from '@/lib/formatDate'
import { usePresignBucketObject } from '../../queries/storageBuckets'

// Seconds; the last one is the server's maximum.
const EXPIRY = [
  { seconds: 900, label: 'share.minutes15' },
  { seconds: 3600, label: 'share.hour1' },
  { seconds: 86400, label: 'share.day1' },
  { seconds: 604800, label: 'share.days7' },
] as const

interface Props {
  bucketId: string
  method: 'GET' | 'PUT'
  initialKey: string
  onClose: () => void
}

/** BucketShareDialog creates a temporary download or upload link for one file. */
export function BucketShareDialog({
  bucketId,
  method,
  initialKey,
  onClose,
}: Readonly<Props>) {
  const { t } = useTranslation('storageBuckets')
  const [key, setKey] = useState(initialKey)
  const [seconds, setSeconds] = useState<number>(EXPIRY[0].seconds)
  const presign = usePresignBucketObject()
  const upload = method === 'PUT'
  const link = presign.data
  const ready = key !== '' && !key.endsWith('/')

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      focusBody
      title={t(upload ? 'share.uploadTitle' : 'share.downloadTitle')}
      subtitle={t(upload ? 'share.uploadHint' : 'share.downloadHint')}
    >
      <form
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!ready) return
          presign.mutate({
            id: bucketId,
            key,
            method,
            expiresSeconds: seconds,
          })
        }}
      >
        <label className="grid gap-1 text-sm">
          {t('share.key')}
          <Input
            className="font-mono text-xs"
            value={key}
            readOnly={!upload}
            onChange={(e) => {
              setKey(e.target.value)
              presign.reset()
            }}
          />
        </label>
        <label className="grid gap-1 text-sm">
          {t('share.expiry')}
          <OptionSelect
            aria-label={t('share.expiry')}
            className="w-full"
            value={String(seconds)}
            onChange={(next) => {
              setSeconds(Number(next))
              presign.reset()
            }}
            options={EXPIRY.map((o) => ({
              value: String(o.seconds),
              label: t(o.label),
            }))}
          />
        </label>
        {link ? (
          <div className="grid gap-1">
            <code className="rounded-md border border-border p-2 font-mono text-xs break-all">
              {link.url}
            </code>
            <p className="text-xs text-muted-foreground">
              {t('share.validUntil', {
                time: formatDateTime(new Date(link.expires_at)),
              })}
            </p>
          </div>
        ) : null}
        {presign.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {t('share.failed')} {presign.error.message}
          </p>
        ) : null}
        <ModalFooter>
          {link ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                void copyText(link.url, undefined, { title: t('share.copied') })
              }}
            >
              {t('share.copy')}
            </Button>
          ) : null}
          <Button type="submit" disabled={!ready || presign.isPending}>
            {presign.isPending ? t('share.creating') : t('share.create')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 6a712cc97d86
