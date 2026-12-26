import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  ShieldCheckGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  SegmentedControl,
  type SegmentedOption,
} from '@/components/ui/segmented-control'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'
import {
  useImageSigning,
  useSaveImageSigning,
  useVerifyImageSigning,
  type ImageSigning,
  type ImageSigningMode,
} from '../../queries/projectImageSigning'
import { ClipReveal } from '@/components/ui/ClipReveal'

type SigningT = (key: string, options?: Record<string, unknown>) => string

// The namespace stays out of the typed resources, which already sit at the compiler depth limit.
function useSigningT(): SigningT {
  const { t } = useTranslation('projectImageSigning' as never)
  // eslint-disable-next-line @typescript-eslint/no-unnecessary-type-assertion
  return t as unknown as SigningT
}

const PEM_HEADER = '-----BEGIN PUBLIC KEY-----'

const BADGE_VARIANT = {
  off: 'muted',
  warn: 'warning',
  enforce: 'success',
} as const

// Draft key: stored keys carry a fingerprint, ones just added do not until saved.
interface DraftKey {
  pem: string
  fingerprint?: string
}

function shortFingerprint(fp: string): string {
  return fp.length > 19 ? `${fp.slice(0, 19)}...` : fp
}

function CopyButton({ value }: Readonly<{ value: string }>) {
  const t = useSigningT()
  const [copied, setCopied] = useState(false)
  const Icon = copied ? CheckGlassIcon : CopyGlassIcon
  return (
    <Button
      type="button"
      size="icon-sm"
      variant="ghost"
      aria-label={t('copy')}
      title={copied ? t('copied') : t('copy')}
      onClick={() => {
        void copyText(value, () => setCopied(true))
      }}
    >
      <Icon className="size-3.5" aria-hidden="true" />
    </Button>
  )
}

function CheckRow({ projectId }: Readonly<{ projectId: string }>) {
  const t = useSigningT()
  const verify = useVerifyImageSigning(projectId)
  const [image, setImage] = useState('')
  const res = verify.data
  const reason = res?.reason
  const reasons: Record<string, string> = {
    no_signature: t('reasons.no_signature'),
    bad_signature: t('reasons.bad_signature'),
    digest_mismatch: t('reasons.digest_mismatch'),
    registry_error: t('reasons.registry_error'),
    no_keys: t('reasons.no_keys'),
  }
  const reasonText = reason ? (reasons[reason] ?? reason) : ''

  return (
    <div className="space-y-1.5">
      <form
        className="flex flex-wrap items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (image.trim()) verify.mutate(image.trim())
        }}
      >
        <label className="min-w-48 flex-1 space-y-1 text-xs text-muted-foreground">
          {t('checkLabel')}
          <Input
            value={image}
            onChange={(e) => setImage(e.target.value)}
            placeholder={t('checkPlaceholder')}
            className="h-8"
          />
        </label>
        <Button
          type="submit"
          size="sm"
          variant="outline"
          disabled={!image.trim() || verify.isPending}
        >
          {verify.isPending ? t('verifying') : t('verify')}
        </Button>
      </form>
      {res ? (
        <p
          role="status"
          className={
            res.verified
              ? 'text-xs text-tone-success'
              : 'text-xs text-tone-danger'
          }
        >
          {res.verified
            ? res.key_fingerprint
              ? t('verifiedWith', {
                  fingerprint: shortFingerprint(res.key_fingerprint),
                })
              : t('verified')
            : t('notVerified', { reason: reasonText })}
          {!res.verified && res.detail ? (
            <span className="text-muted-foreground"> {res.detail}</span>
          ) : null}
        </p>
      ) : null}
      {verify.error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {verify.error.message}
        </p>
      ) : null}
    </div>
  )
}

function Form({
  projectId,
  current,
}: Readonly<{ projectId: string; current: ImageSigning }>) {
  const t = useSigningT()
  const tf = useActionFeedbackT()
  const save = useSaveImageSigning(projectId)
  const [mode, setMode] = useState<ImageSigningMode>(current.mode)
  const [keys, setKeys] = useState<DraftKey[]>(current.keys)
  const [pem, setPem] = useState('')

  const options: SegmentedOption<ImageSigningMode>[] = [
    { value: '', label: t('mode.default') },
    { value: 'off', label: t('mode.off') },
    { value: 'warn', label: t('mode.warn') },
    { value: 'enforce', label: t('mode.enforce') },
  ]
  const pemTrimmed = pem.trim()
  const pemBad = pemTrimmed !== '' && !pemTrimmed.startsWith(PEM_HEADER)
  const canAdd = pemTrimmed !== '' && !pemBad
  const enforceNoKeys = mode === 'enforce' && keys.length === 0
  const dirty =
    mode !== current.mode ||
    keys.length !== current.keys.length ||
    keys.some((k, i) => k.pem !== current.keys[i]?.pem)
  const error = save.error

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <Badge variant={BADGE_VARIANT[current.effective_mode]}>
          {t(`effective.${current.effective_mode}`)}
          {current.mode === '' ? ` (${t('instanceDefault')})` : ''}
        </Badge>
        <SegmentedControl
          aria-label={t('modeLabel')}
          value={mode}
          onValueChange={setMode}
          options={options}
          className="w-80 max-w-full"
        />
        <Button
          type="button"
          size="sm"
          disabled={!dirty || enforceNoKeys || save.isPending}
          onClick={() => {
            void save.mutateAsync({ mode, keys: keys.map((k) => k.pem) }).then(
              () => toast.add({ title: tf('signingSaved'), type: 'success' }),
              () => {},
            )
          }}
        >
          {t('save')}
        </Button>
      </div>
      {enforceNoKeys ? (
        <p role="alert" className="text-xs text-tone-warning">
          {t('enforceNoKeys')}
        </p>
      ) : null}

      <div className="space-y-1">
        <p className="text-xs font-medium text-muted-foreground">
          {t('keysTitle')}
        </p>
        {keys.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('noKeys')}</p>
        ) : (
          <ul className="space-y-1">
            {keys.map((k, i) => (
              <li
                key={`${k.fingerprint ?? 'new'}-${i}`}
                className="flex items-center gap-1 rounded-md border px-2 py-0.5"
              >
                <code className="min-w-0 flex-1 truncate font-mono text-xs">
                  <ClipReveal text={k.fingerprint} />
                  {k.fingerprint
                    ? shortFingerprint(k.fingerprint)
                    : t('pendingKey')}
                </code>
                {k.fingerprint ? <CopyButton value={k.fingerprint} /> : null}
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t('remove', {
                    fingerprint: k.fingerprint
                      ? shortFingerprint(k.fingerprint)
                      : t('pendingKey'),
                  })}
                  onClick={() => setKeys(keys.filter((_, j) => j !== i))}
                >
                  <TrashGlassIcon className="size-3.5" aria-hidden="true" />
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="flex flex-wrap items-end gap-2">
        <label className="min-w-48 flex-1 space-y-1 text-xs text-muted-foreground">
          {t('addLabel')}
          <Textarea
            value={pem}
            onChange={(e) => setPem(e.target.value)}
            placeholder={t('addPlaceholder')}
            aria-invalid={pemBad || undefined}
            rows={2}
            className="min-h-10 font-mono text-xs"
          />
        </label>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!canAdd}
          onClick={() => {
            setKeys([...keys, { pem: pemTrimmed }])
            setPem('')
          }}
        >
          {t('add')}
        </Button>
      </div>
      {pemBad ? (
        <p role="alert" className="text-xs text-tone-danger">
          {t('badPem')}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {error.message}
        </p>
      ) : null}

      <CheckRow projectId={projectId} />
    </div>
  )
}

// Per-project image signature policy: mode, trusted public keys and a one-off signature check.
export function ImageSigningCard({
  projectId,
}: Readonly<{ projectId: string }>) {
  const t = useSigningT()
  const query = useImageSigning(projectId)
  const data = query.data

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ShieldCheckGlassIcon className="size-4" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      </CardHeader>
      <CardContent>
        {query.error ? (
          <p role="alert" className="text-xs text-tone-danger">
            {query.error.message}
          </p>
        ) : null}
        {data ? (
          <Form
            // Remount after a save so the draft follows the stored policy.
            key={`${data.mode}-${data.keys.map((k) => k.fingerprint).join(',')}`}
            projectId={projectId}
            current={data}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: a4bc553b161c
