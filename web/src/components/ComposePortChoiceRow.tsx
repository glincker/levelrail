import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { portKey } from '../lib/composeChoices'
import type {
  ComposePortEntry,
  PortChoice,
  PortChoiceMode,
} from '../types/composeChoices'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'

export function ComposePortChoiceRow({
  entry,
  onChoice,
}: {
  entry: ComposePortEntry
  onChoice: (choice: PortChoice) => void
}) {
  const { t } = useTranslation('compose')
  const [confirmPublic, setConfirmPublic] = useState(false)
  const { suggestion } = entry
  const current = entry.choice
  const udp = suggestion.protocol === 'udp'
  const port = `${suggestion.service} ${suggestion.container_port}${udp ? '/udp' : ''}`
  const base = {
    service: suggestion.service,
    container_port: suggestion.container_port,
    protocol: suggestion.protocol,
  }

  function setMode(mode: PortChoiceMode) {
    if (mode !== 'keep') {
      onChoice({ ...base, mode })
      return
    }
    onChoice({
      ...base,
      mode,
      bind: 'private',
      host_port: suggestion.host_port,
    })
  }

  return (
    <li
      className="grid gap-1.5 rounded-md border border-border p-2 text-xs"
      data-port={portKey(suggestion)}
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-foreground">{port}</span>
        <NativeSelect
          aria-label={t('choices.modeLabel', { port })}
          value={current?.mode ?? 'file'}
          onChange={(e) => {
            setMode(e.target.value as PortChoiceMode)
          }}
        >
          <option value="file">{t('choices.mode.file')}</option>
          {udp ? null : (
            <option value="domain">{t('choices.mode.domain')}</option>
          )}
          <option value="keep">{t('choices.mode.keep')}</option>
          <option value="skip">{t('choices.mode.skip')}</option>
        </NativeSelect>
        {current?.mode === 'keep' ? (
          <>
            <Input
              type="number"
              min={1}
              max={65535}
              className="w-24"
              aria-label={t('choices.hostPortLabel', { port })}
              value={current.host_port ?? ''}
              onChange={(e) => {
                onChoice({
                  ...current,
                  host_port: Number(e.target.value) || undefined,
                })
              }}
            />
            <NativeSelect
              aria-label={t('choices.bindLabel', { port })}
              value={current.bind === 'public' ? 'public' : 'private'}
              onChange={(e) => {
                if (e.target.value === 'public') setConfirmPublic(true)
                else onChoice({ ...current, bind: 'private' })
              }}
            >
              <option value="private">{t('choices.bind.private')}</option>
              <option value="public">{t('choices.bind.public')}</option>
            </NativeSelect>
          </>
        ) : null}
        {current?.mode === 'domain' ? (
          <Input
            className="w-56"
            aria-label={t('choices.domainLabel', { port })}
            placeholder={t('choices.domainPlaceholder')}
            value={current.domain ?? ''}
            onChange={(e) => {
              onChoice({ ...current, domain: e.target.value || undefined })
            }}
          />
        ) : null}
      </div>
      {current || suggestion.mode === 'file' ? null : (
        <div className="flex flex-wrap items-center gap-2 text-muted-foreground">
          <span>
            {t('choices.suggested', {
              mode: t(`choices.mode.${suggestion.mode}`),
            })}
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            aria-label={t('choices.useSuggestionFor', { port })}
            onClick={() => {
              onChoice(suggestion)
            }}
          >
            {t('choices.useSuggestion')}
          </Button>
        </div>
      )}
      {confirmPublic && current ? (
        <ConfirmDialog
          open
          onOpenChange={setConfirmPublic}
          title={t('choices.publicTitle')}
          description={t('choices.publicDescription', { port })}
          confirmLabel={t('choices.publicConfirm')}
          onConfirm={() => {
            onChoice({ ...current, bind: 'public' })
            setConfirmPublic(false)
          }}
        />
      ) : null}
    </li>
  )
}

// ref: ce8c57cf8bfe
