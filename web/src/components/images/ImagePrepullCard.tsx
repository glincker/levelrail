import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useAbilities } from '@/hooks/useAbilities'
import { useNodeListOptional } from '@/queries/nodes'
import { useImagePrepull } from './useImagePrepull'

// Warms a node with an image before a deploy; the server limits it to Root.
export function ImagePrepullCard({
  defaultNode = '',
  defaultRef = '',
}: {
  defaultNode?: string
  defaultRef?: string
}) {
  const { t } = useTranslation('imagePrepull')
  const ids = useId()
  const { can } = useAbilities()
  const nodes = useNodeListOptional().data ?? []
  const prepull = useImagePrepull()
  const [node, setNode] = useState(defaultNode)
  const [ref, setRef] = useState(defaultRef)
  const allowed = can('root')

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!allowed || ref.trim() === '') return
    prepull.mutate({ node, ref: ref.trim() })
  }

  return (
    <form
      onSubmit={onSubmit}
      className="flex flex-col gap-2"
      aria-label={t('title')}
    >
      <p className="text-sm font-medium">{t('title')}</p>
      <div className="flex flex-wrap items-end gap-2">
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${ids}-node`}>{t('node')}</Label>
          <NativeSelect
            id={`${ids}-node`}
            value={node}
            disabled={!allowed}
            onChange={(e) => {
              setNode(e.target.value)
            }}
          >
            <option value="">{t('local')}</option>
            {nodes.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </NativeSelect>
        </div>
        <div className="flex min-w-48 flex-1 flex-col gap-1">
          <Label htmlFor={`${ids}-ref`}>{t('image')}</Label>
          <Input
            id={`${ids}-ref`}
            value={ref}
            placeholder={t('imagePlaceholder')}
            disabled={!allowed}
            onChange={(e) => {
              setRef(e.target.value)
            }}
          />
        </div>
        <Button
          type="submit"
          disabled={!allowed || ref.trim() === '' || prepull.isPending}
        >
          {prepull.isPending ? t('pulling') : t('pull')}
        </Button>
      </div>
      {!allowed ? (
        <p className="text-xs text-muted-foreground">{t('rootOnly')}</p>
      ) : null}
      {prepull.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {prepull.error.message}
        </p>
      ) : null}
      {prepull.isSuccess ? (
        <p role="status" className="text-sm text-tone-success">
          {t('done', { ref: prepull.data.ref })}
        </p>
      ) : null}
    </form>
  )
}

// ref: 0c6f43a23f0d
