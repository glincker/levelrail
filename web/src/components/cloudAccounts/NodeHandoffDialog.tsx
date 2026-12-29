import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import {
  useClaimProfile,
  useReleaseNode,
  type ClaimResult,
  type ReleaseResult,
} from '../../queries/nodeHandoff'

type HandoffTarget =
  | { mode: 'release'; nodeId: string; nodeName: string }
  | { mode: 'claim'; profileId: string; profileName: string }

function parseRecord(text: string): Record<string, unknown> | null {
  try {
    const v: unknown = JSON.parse(text)
    return v !== null && typeof v === 'object' && !Array.isArray(v)
      ? (v as Record<string, unknown>)
      : null
  } catch {
    return null
  }
}

export function NodeHandoffDialog({
  target,
  onClose,
}: Readonly<{ target: HandoffTarget; onClose: () => void }>) {
  const { t } = useTranslation('cloudAccounts')
  const release = useReleaseNode()
  const claim = useClaimProfile()
  const [toKey, setToKey] = useState('')
  const [confirm, setConfirm] = useState('')
  const [recordText, setRecordText] = useState('')
  const [force, setForce] = useState(false)
  const [ackHolder, setAckHolder] = useState(false)
  const [hostKey, setHostKey] = useState('')
  const [released, setReleased] = useState<ReleaseResult | null>(null)
  const [claimed, setClaimed] = useState<ClaimResult | null>(null)

  const isRelease = target.mode === 'release'
  const record = parseRecord(recordText)
  const error = (isRelease ? release.error : claim.error)?.message

  const submit = () => {
    if (target.mode === 'release') {
      release.mutate(
        { nodeId: target.nodeId, toKeyId: toKey.trim(), confirm },
        { onSuccess: setReleased },
      )
      return
    }
    claim.mutate(
      {
        profileId: target.profileId,
        record: force ? undefined : (record ?? undefined),
        force,
        acknowledgeOtherHolder: force && ackHolder ? true : undefined,
        nodeName: force ? confirm : undefined,
        hostKey: hostKey || undefined,
      },
      { onSuccess: setClaimed },
    )
  }

  const ready = isRelease
    ? toKey.trim() !== '' && confirm === target.nodeName
    : force
      ? confirm !== ''
      : record !== null
  const pendingKeys =
    claimed?.status === 'pending_host_key'
      ? (claimed.result?.host_keys ?? [])
      : []

  return (
    <ModalShell
      open={true}
      onOpenChange={(open) => !open && onClose()}
      size="sm"
      title={t(isRelease ? 'handoff.releaseTitle' : 'handoff.claimTitle')}
      subtitle={t(isRelease ? 'handoff.releaseHelp' : 'handoff.claimHelp')}
      focusBody
    >
      <div className="grid gap-4">
        {released ? (
          <div className="space-y-2">
            <p className="text-sm">{t('handoff.released')}</p>
            <textarea
              readOnly
              aria-label={t('handoff.released')}
              className="h-32 w-full rounded-md border bg-muted p-2 font-mono text-xs"
              value={JSON.stringify(released.record, null, 2)}
            />
          </div>
        ) : (
          <div className="space-y-2">
            {isRelease ? (
              <Input
                placeholder={t('handoff.toKey')}
                aria-label={t('handoff.toKey')}
                value={toKey}
                onChange={(e) => {
                  setToKey(e.target.value)
                }}
              />
            ) : (
              <>
                <label className="flex items-center gap-2 text-sm">
                  <input
                    type="checkbox"
                    checked={force}
                    onChange={(e) => {
                      setForce(e.target.checked)
                      setAckHolder(false)
                    }}
                  />
                  {t('handoff.force')}
                </label>
                {force ? (
                  <>
                    <Alert variant="destructive">
                      <AlertDescription>
                        {t('handoff.forceWarning')}
                      </AlertDescription>
                    </Alert>
                    <label className="flex items-center gap-2 text-sm">
                      <input
                        type="checkbox"
                        checked={ackHolder}
                        onChange={(e) => {
                          setAckHolder(e.target.checked)
                        }}
                      />
                      {t('handoff.acknowledgeHolder')}
                    </label>
                  </>
                ) : (
                  <textarea
                    className="h-28 w-full rounded-md border p-2 font-mono text-xs"
                    placeholder={t('handoff.recordPlaceholder')}
                    aria-label={t('handoff.recordPlaceholder')}
                    value={recordText}
                    onChange={(e) => {
                      setRecordText(e.target.value)
                    }}
                  />
                )}
              </>
            )}
            {isRelease || force ? (
              <Input
                placeholder={t('handoff.typeName', {
                  name: isRelease ? target.nodeName : '',
                })}
                aria-label={t('handoff.typeName', {
                  name: isRelease ? target.nodeName : '',
                })}
                value={confirm}
                onChange={(e) => {
                  setConfirm(e.target.value)
                }}
              />
            ) : null}
            {pendingKeys.map((k) => (
              <label
                key={k.fingerprint}
                className="flex items-center gap-2 text-xs"
              >
                <input
                  type="radio"
                  name="handoff-hostkey"
                  checked={hostKey === k.fingerprint}
                  onChange={() => {
                    setHostKey(k.fingerprint)
                  }}
                />
                <code className="font-mono break-all">{k.fingerprint}</code>
              </label>
            ))}
            {claimed && pendingKeys.length === 0 ? (
              <p className="text-sm">{t('handoff.claimStarted')}</p>
            ) : null}
            {error ? (
              <Alert variant="destructive">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            ) : null}
          </div>
        )}
        <ModalFooter>
          <Button variant="outline" onClick={onClose}>
            {t('handoff.close')}
          </Button>
          {released ? null : (
            <Button
              disabled={
                !ready ||
                release.isPending ||
                claim.isPending ||
                (pendingKeys.length > 0 && hostKey === '')
              }
              onClick={submit}
            >
              {t(isRelease ? 'handoff.release' : 'handoff.claim')}
            </Button>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: d6b68081c5fb
