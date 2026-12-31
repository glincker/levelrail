import { useEffect, useState, type FormEvent, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { SendGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { subscribeAiChatDraft, takeAiChatDraft } from '../lib/aiChatSeed'

export function AiChatComposer({
  onSend,
  disabled,
}: Readonly<{
  onSend: (content: string) => void
  disabled: boolean
}>) {
  const { t } = useTranslation('aiAssistant')
  const [value, setValue] = useState('')

  useEffect(() => {
    const fill = () => {
      const draft = takeAiChatDraft()
      if (draft) setValue(draft)
    }
    fill()
    return subscribeAiChatDraft(fill)
  }, [])

  function submit() {
    const trimmed = value.trim()
    if (!trimmed || disabled) return
    onSend(trimmed)
    setValue('')
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    submit()
  }

  function handleKeyDown(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault()
      submit()
    }
  }

  return (
    <form
      onSubmit={handleSubmit}
      className="flex items-end gap-2 border-t border-border pt-3"
    >
      <Textarea
        value={value}
        onChange={(e) => {
          setValue(e.target.value)
        }}
        onKeyDown={handleKeyDown}
        placeholder={t('composer.placeholder')}
        disabled={disabled}
        className="min-h-10 flex-1 resize-none"
        aria-label={t('composer.label')}
      />
      <Button type="submit" size="icon" disabled={disabled || !value.trim()}>
        <SendGlassIcon size="1.4em" />
        <span className="sr-only">{t('composer.send')}</span>
      </Button>
    </form>
  )
}
