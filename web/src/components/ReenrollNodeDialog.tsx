import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  RefreshCwGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { BriefText } from '@/components/ui/brief-text'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import {
  reenrollCommand,
  useCreateNodeReenrollToken,
} from '../queries/nodeCert'
import type { NodeReenrollTokenResponse } from '../types/nodeCert'
import type { NodeResource } from '../types/nodeDetail'
import { formatTime } from '@/lib/formatDate'

// Generates a re-enrollment token for an existing node and shows the
// command once, the same shape as AddNodeDialog.
export function ReenrollNodeDialog({
  node,
  defaultOpen = false,
  triggerLabel,
  onCreated,
}: {
  node: NodeResource
  defaultOpen?: boolean
  triggerLabel?: string
  onCreated?: () => void
}) {
  const { t } = useTranslation('nodes')
  const [open, setOpen] = useState(defaultOpen)
  const [created, setCreated] = useState<NodeReenrollTokenResponse | null>(null)
  const [copied, setCopied] = useState(false)
  const [editedAddr, setEditedAddr] = useState<string | null>(null)
  const controlPlaneAddr =
    editedAddr ??
    created?.control_plane_address ??
    `${window.location.hostname}:9443`
  const createToken = useCreateNodeReenrollToken()
  const command = created ? reenrollCommand(created, controlPlaneAddr) : ''

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setCreated(null)
      setEditedAddr(null)
      setCopied(false)
      createToken.reset()
    }
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          setOpen(true)
        }}
      >
        <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
        {triggerLabel ?? t('reenroll.trigger')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="md"
        title={t('reenroll.title', { name: node.name })}
      >
        <div className="space-y-4">
          <BriefText text={t('reenroll.description')} />
          {created ? (
            <>
              <div className="flex items-start gap-2 rounded-lg border border-tone-warning-border bg-tone-warning-soft p-2.5 text-tone-warning">
                <TriangleAlertGlassIcon className="mt-0.5 size-6 shrink-0 text-tone-warning" />
                <p className="text-sm">
                  {t('reenroll.shownOnce', {
                    time: formatTime(new Date(created.expires_at)),
                  })}
                </p>
              </div>
              <Field>
                <FieldLabel htmlFor="reenroll-control-plane-addr">
                  {t('reenroll.addrLabel')}
                </FieldLabel>
                <Input
                  id="reenroll-control-plane-addr"
                  value={controlPlaneAddr}
                  onChange={(e) => {
                    setEditedAddr(e.target.value)
                    setCopied(false)
                  }}
                  className="font-mono"
                />
                <FieldDescription>{t('reenroll.addrHint')}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="reenroll-command">
                  {t('reenroll.runOnNode')}
                </FieldLabel>
                <div className="flex items-start gap-2 rounded-lg border border-input bg-muted/50 p-2">
                  <code
                    id="reenroll-command"
                    className="min-w-0 flex-1 overflow-x-auto text-sm break-all whitespace-pre-wrap"
                  >
                    {command}
                  </code>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      void copyText(command, () => {
                        setCopied(true)
                      })
                    }}
                  >
                    {copied ? (
                      <CheckGlassIcon size="1.4em" />
                    ) : (
                      <CopyGlassIcon size="1.4em" />
                    )}
                    {copied ? t('reenroll.copied') : t('reenroll.copy')}
                  </Button>
                </div>
                <FieldDescription>{t('reenroll.afterHint')}</FieldDescription>
              </Field>
              <ModalFooter>
                <Button
                  type="button"
                  onClick={() => {
                    handleOpenChange(false)
                  }}
                >
                  {t('reenroll.done')}
                </Button>
              </ModalFooter>
            </>
          ) : (
            <>
              {createToken.isError ? (
                <Alert variant="destructive">
                  <TriangleAlertGlassIcon
                    className="text-tone-warning"
                    size="1.7em"
                  />
                  <AlertDescription>
                    {createToken.error.message}
                  </AlertDescription>
                </Alert>
              ) : null}
              <ModalFooter>
                <Button
                  type="button"
                  disabled={createToken.isPending}
                  onClick={() => {
                    createToken.mutate(node.id, {
                      onSuccess: (res) => {
                        setCreated(res)
                        onCreated?.()
                      },
                    })
                  }}
                >
                  {createToken.isPending
                    ? t('reenroll.generating')
                    : t('reenroll.generate')}
                </Button>
              </ModalFooter>
            </>
          )}
        </div>
      </ModalShell>
    </>
  )
}
