import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { Input } from '@/components/ui/input'
import { useAttachAppTag, useTags } from '../queries/tags'
import { tagNameProblem } from '../lib/formChecks'
import { FieldProblem } from './FieldProblem'

/** AddTagDialog is opened from the overview overflow menu so the header carries no lone add button. */
export function AddTagDialog({
  appName,
  open,
  onOpenChange,
}: {
  appName: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation('common')
  const [value, setValue] = useState('')
  const { data: allTags } = useTags()
  const attachTag = useAttachAppTag(appName)

  const problem = tagNameProblem(value.trim().toLowerCase())

  const add = () => {
    const name = value.trim()
    if (!name || problem) return
    attachTag.mutate(name, {
      onSuccess: () => {
        setValue('')
        onOpenChange(false)
      },
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('overviewHero.addTagTitle')}
      focusBody
    >
      <div className="grid gap-4">
        <form
          className="flex items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            add()
          }}
        >
          <Input
            autoFocus
            value={value}
            onChange={(e) => setValue(e.target.value)}
            placeholder={t('overviewHero.tagName')}
            list="overview-tag-suggestions"
            aria-label={t('overviewHero.tagName')}
            className="h-8 text-sm"
            aria-invalid={problem !== null}
          />
          <datalist id="overview-tag-suggestions">
            {(allTags ?? []).map((tag) => (
              <option key={tag.id} value={tag.name} />
            ))}
          </datalist>
          <Button
            type="submit"
            size="sm"
            disabled={!value.trim() || problem !== null || attachTag.isPending}
          >
            {attachTag.isPending
              ? t('overviewHero.tagAdding')
              : t('overviewHero.tagAdd')}
          </Button>
        </form>
        <FieldProblem problem={problem} />
        {attachTag.isError ? (
          <p role="alert" className="text-xs text-destructive">
            {attachTag.error.message}
          </p>
        ) : null}
      </div>
    </ModalShell>
  )
}
