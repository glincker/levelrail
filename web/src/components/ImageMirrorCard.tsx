import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../queries/runtimeSettings'
import type { RuntimeSettingWrite } from '../types/runtimeSettings'

export const MIRROR_PREFIX_SETTING = 'registry.mirror_prefix'
export const MIRROR_ALL_SETTING = 'registry.mirror_all_pulls'
export const MIRROR_RULES_SETTING = 'registry.mirror_rules'
export const MIRROR_CREDENTIAL_SETTING = 'registry.mirror_credential'
export const DOWNLOAD_MIRROR_SETTING = 'downloads.mirror_url'

function lines(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '')
}

// ImageMirrorCard edits where images are pulled from. It renders nothing when
// the settings cannot be read.
export function ImageMirrorCard({
  credentialNames,
}: {
  credentialNames: string[]
}) {
  const { t } = useTranslation('settings')
  const { data } = useRuntimeSettings([
    MIRROR_PREFIX_SETTING,
    MIRROR_ALL_SETTING,
    MIRROR_RULES_SETTING,
    MIRROR_CREDENTIAL_SETTING,
    DOWNLOAD_MIRROR_SETTING,
  ])
  const save = useSetRuntimeSetting()
  const [prefix, setPrefix] = useState<string | null>(null)
  const [all, setAll] = useState<boolean | null>(null)
  const [rules, setRules] = useState<string | null>(null)
  const [credential, setCredential] = useState<string | null>(null)

  const [download, setDownload] = useState<string | null>(null)

  const find = (key: string) => data?.settings.find((s) => s.key === key)
  const saved = {
    prefix: find(MIRROR_PREFIX_SETTING),
    all: find(MIRROR_ALL_SETTING),
    rules: find(MIRROR_RULES_SETTING),
    credential: find(MIRROR_CREDENTIAL_SETTING),
  }
  if (!saved.prefix || !saved.all || !saved.rules || !saved.credential) {
    return null
  }

  const savedRules = Array.isArray(saved.rules.value)
    ? saved.rules.value.join('\n')
    : ''
  const prefixText = prefix ?? String(saved.prefix.value ?? '')
  const allOn = all ?? saved.all.value === true
  const rulesText = rules ?? savedRules
  const credentialName = credential ?? String(saved.credential.value ?? '')

  const downloadSetting = find(DOWNLOAD_MIRROR_SETTING)
  const savedDownload = String(downloadSetting?.value ?? '')
  const downloadText = download ?? savedDownload

  const changes: [string, RuntimeSettingWrite][] = []
  if (downloadText.trim() !== savedDownload) {
    changes.push([DOWNLOAD_MIRROR_SETTING, downloadText.trim()])
  }
  if (prefixText.trim() !== String(saved.prefix.value ?? '')) {
    changes.push([MIRROR_PREFIX_SETTING, prefixText.trim()])
  }
  if (lines(rulesText).join('\n') !== savedRules) {
    changes.push([MIRROR_RULES_SETTING, lines(rulesText)])
  }
  if (credentialName !== String(saved.credential.value ?? '')) {
    changes.push([MIRROR_CREDENTIAL_SETTING, credentialName])
  }
  // Last, so the switch never turns on against the previous prefix.
  if (allOn !== (saved.all.value === true)) {
    changes.push([MIRROR_ALL_SETTING, allOn])
  }

  async function submit() {
    try {
      for (const [key, value] of changes) {
        await save.mutateAsync({ key, value })
      }
      setPrefix(null)
      setAll(null)
      setRules(null)
      setCredential(null)
      setDownload(null)
      toast.add({ title: t('imageMirror.saved'), type: 'success' })
    } catch (error) {
      toast.add({
        title: t('imageMirror.error'),
        description: error instanceof Error ? error.message : undefined,
        type: 'error',
      })
    }
  }

  // A saved name stays selectable even when its credential was removed.
  const names = [...new Set([...credentialNames, credentialName])].filter(
    (name) => name !== '',
  )

  return (
    <form
      className="space-y-4 p-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (changes.length > 0) void submit()
      }}
    >
      <div className="space-y-1">
        <label htmlFor="mirror-prefix" className="text-sm font-medium">
          {t('imageMirror.prefixLabel')}
        </label>
        <Input
          id="mirror-prefix"
          className="max-w-md"
          placeholder="art.example.com/remote"
          value={prefixText}
          aria-describedby="mirror-prefix-hint"
          onChange={(e) => {
            setPrefix(e.target.value)
          }}
        />
        <p id="mirror-prefix-hint" className="text-xs text-muted-foreground">
          {t('imageMirror.prefixHint')}
        </p>
      </div>
      <label className="flex items-start gap-2 text-sm">
        <input
          type="checkbox"
          className="mt-1 accent-primary"
          checked={allOn}
          onChange={(e) => {
            setAll(e.target.checked)
          }}
        />
        <span className="min-w-0">
          <span className="font-medium">{t('imageMirror.allLabel')}</span>
          <span className="block text-xs text-muted-foreground">
            {t('imageMirror.allHint')}
          </span>
        </span>
      </label>
      <div className="space-y-1">
        <label htmlFor="mirror-rules" className="text-sm font-medium">
          {t('imageMirror.rulesLabel')}
        </label>
        <textarea
          id="mirror-rules"
          rows={3}
          className="block w-full max-w-md rounded-md border border-border bg-background p-2 font-mono text-sm"
          placeholder="docker.io=art.example.com/dockerhub"
          value={rulesText}
          aria-describedby="mirror-rules-hint"
          onChange={(e) => {
            setRules(e.target.value)
          }}
        />
        <p id="mirror-rules-hint" className="text-xs text-muted-foreground">
          {t('imageMirror.rulesHint')}
        </p>
      </div>
      <div className="space-y-1">
        <label htmlFor="mirror-credential" className="text-sm font-medium">
          {t('imageMirror.credentialLabel')}
        </label>
        <select
          id="mirror-credential"
          className="block w-full max-w-md rounded-md border border-border bg-background p-2 text-sm"
          value={credentialName}
          aria-describedby="mirror-credential-hint"
          onChange={(e) => {
            setCredential(e.target.value)
          }}
        >
          <option value="">{t('imageMirror.anonymous')}</option>
          {names.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </select>
        <p
          id="mirror-credential-hint"
          className="text-xs text-muted-foreground"
        >
          {t('imageMirror.credentialHint')}
        </p>
      </div>
      {downloadSetting && (
        <div className="space-y-1">
          <label htmlFor="download-mirror" className="text-sm font-medium">
            {t('imageMirror.downloadLabel')}
          </label>
          <Input
            id="download-mirror"
            type="url"
            className="max-w-md"
            placeholder="https://art.example.com/generic"
            value={downloadText}
            aria-describedby="download-mirror-hint"
            onChange={(e) => {
              setDownload(e.target.value)
            }}
          />
          <p
            id="download-mirror-hint"
            className="text-xs text-muted-foreground"
          >
            {t('imageMirror.downloadHint')}
          </p>
        </div>
      )}
      <Button
        type="submit"
        size="sm"
        disabled={changes.length === 0 || save.isPending}
      >
        {t('imageMirror.save')}
      </Button>
    </form>
  )
}

// ref: 67f0d74add35
