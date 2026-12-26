import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Button } from '@/components/ui/button'
import { Banner } from '@/components/ui/banner'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { BrandTile } from '@/components/BrandLogoBadge'
import {
  connectExistingGitHubApp,
  githubAppKeys,
  previewExistingGitHubApp,
  type GitHubAppExisting,
} from '../queries/githubApp'

// The private key lives only in this component's state, never in a query,
// mutation cache or draft. Mount it only while open so closing drops it.
export function GitHubAppExistingDialog({
  onOpenChange,
}: Readonly<{ onOpenChange: (open: boolean) => void }>) {
  const { t } = useTranslation('settings')
  const queryClient = useQueryClient()
  const [instanceURL, setInstanceURL] = useState('')
  const [appID, setAppID] = useState('')
  const [privateKey, setPrivateKey] = useState('')
  const [preview, setPreview] = useState<GitHubAppExisting | null>(null)
  const [connected, setConnected] = useState<GitHubAppExisting | null>(null)
  const [replace, setReplace] = useState(false)
  const [updateWebhook, setUpdateWebhook] = useState(false)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  // Drops answers for inputs that were edited while GitHub was being asked.
  const generation = useRef(0)

  const appIDNum = Number(appID)
  const hasInputs =
    Number.isInteger(appIDNum) && appIDNum > 0 && privateKey.trim() !== ''
  const needsReplace = Boolean(preview?.connected_app_id)
  const canSubmit =
    hasInputs && !pending && (!preview || !needsReplace || replace)

  function edited(set: (value: string) => void, value: string) {
    generation.current += 1
    set(value)
    setPreview(null)
    setReplace(false)
    setUpdateWebhook(false)
    setPending(false)
    setError('')
  }

  async function submit() {
    if (!canSubmit) return
    const run = ++generation.current
    const req = {
      app_id: appIDNum,
      private_key: privateKey,
      instance_url: instanceURL.trim() || undefined,
    }
    const checked = preview
    setPending(true)
    setError('')
    if (checked) setPrivateKey('')
    try {
      if (!checked) {
        const found = await previewExistingGitHubApp(req)
        if (run === generation.current) setPreview(found)
      } else {
        const saved = await connectExistingGitHubApp({
          ...req,
          replace: needsReplace || undefined,
          connected_app_id: checked.connected_app_id,
          update_webhook: updateWebhook || undefined,
        })
        void queryClient.invalidateQueries({ queryKey: githubAppKeys.all })
        toast.add({ title: t('githubExisting.connected'), type: 'success' })
        if (saved.warnings?.length) setConnected(saved)
        else onOpenChange(false)
      }
    } catch (err) {
      if (run === generation.current) {
        setError(err instanceof Error ? err.message : String(err))
        // The key was cleared on connect, so the check has to run again.
        if (checked) setPreview(null)
      }
    } finally {
      if (run === generation.current) setPending(false)
    }
  }

  return (
    <ModalShell
      open
      onOpenChange={onOpenChange}
      size="md"
      focusBody
      keepOpenOnOutsidePress
      logo={<BrandTile name="github" label="GitHub" size="md" />} // i18n-ignore
      title={t('githubExisting.title')}
      subtitle={t('githubExisting.subtitle')}
    >
      {connected ? (
        <div className="space-y-4">
          <Banner variant="warning" title={t('githubExisting.warningsTitle')}>
            <ul className="list-disc ps-4">
              {connected.warnings?.map((warning) => (
                <li key={warning}>{warning}</li>
              ))}
            </ul>
          </Banner>
          <ModalFooter>
            <Button type="button" onClick={() => onOpenChange(false)}>
              {t('githubExisting.done')}
            </Button>
          </ModalFooter>
        </div>
      ) : (
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
        >
          <Field>
            <FieldLabel htmlFor="gh-existing-instance">
              {t('githubManualDialog.instanceLabel')}
            </FieldLabel>
            <Input
              id="gh-existing-instance"
              className="font-mono"
              autoComplete="off"
              spellCheck={false}
              placeholder="https://github.com"
              value={instanceURL}
              onChange={(e) => edited(setInstanceURL, e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="gh-existing-app-id">
              {t('githubManualDialog.appId')}
            </FieldLabel>
            <Input
              id="gh-existing-app-id"
              type="number"
              inputMode="numeric"
              placeholder="123456"
              value={appID}
              onChange={(e) => edited(setAppID, e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="gh-existing-key">
              {t('githubManualDialog.privateKey')}
            </FieldLabel>
            <Textarea
              id="gh-existing-key"
              className="font-mono text-xs"
              rows={5}
              autoComplete="off"
              spellCheck={false}
              placeholder="-----BEGIN RSA PRIVATE KEY-----"
              value={privateKey}
              onChange={(e) => edited(setPrivateKey, e.target.value)}
            />
            <FieldDescription>
              {t('githubManualDialog.privateKeyHint')}
            </FieldDescription>
          </Field>

          {preview ? (
            <div className="space-y-3" role="status">
              <p className="text-sm font-medium text-foreground">
                {t('githubExisting.found', {
                  name: preview.name,
                  owner: preview.owner_login,
                  count: preview.installations.length,
                })}
              </p>
              {preview.missing_permissions.length > 0 ? (
                <Banner
                  variant="warning"
                  title={t('githubExisting.missingTitle')}
                >
                  <ul className="list-disc ps-4">
                    {preview.missing_permissions.map((gap) => (
                      <li key={gap.name}>
                        {t('githubExisting.gap', {
                          name: gap.name,
                          required: gap.required,
                          granted: gap.granted || t('githubExisting.none'),
                        })}
                      </li>
                    ))}
                  </ul>
                </Banner>
              ) : (
                <p className="text-sm text-muted-foreground">
                  {t('githubExisting.noGaps')}
                </p>
              )}
              {needsReplace ? (
                <label className="flex items-center gap-2 text-sm">
                  <Checkbox
                    checked={replace}
                    onCheckedChange={(v) => setReplace(v === true)}
                  />
                  {t('githubExisting.replace', {
                    id: preview.connected_app_id,
                  })}
                </label>
              ) : null}
              {preview.target_webhook_url ? (
                <label className="flex items-center gap-2 text-sm break-all">
                  <Checkbox
                    checked={updateWebhook}
                    onCheckedChange={(v) => setUpdateWebhook(v === true)}
                  />
                  {t('githubExisting.updateWebhook', {
                    url: preview.target_webhook_url,
                  })}
                </label>
              ) : null}
            </div>
          ) : null}

          {error ? (
            <p className="text-sm text-destructive" role="alert">
              {error}
            </p>
          ) : null}

          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              {t('githubExisting.cancel')}
            </Button>
            <Button type="submit" disabled={!canSubmit}>
              {preview
                ? t('githubManualDialog.connect')
                : t('githubExisting.check')}
            </Button>
          </ModalFooter>
        </form>
      )}
    </ModalShell>
  )
}

// ref: eaa12c55c96f
