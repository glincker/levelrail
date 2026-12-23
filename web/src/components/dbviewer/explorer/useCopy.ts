import { copyText } from '@/lib/clipboard'
import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'

export type CopyDoneKey =
  | 'viewer.grid.copied'
  | 'viewer.grid.copied_csv'
  | 'viewer.grid.copied_json'
  | 'viewer.grid.copied_insert'
  | 'viewer.structure.ddlCopied'

export function useCopy(): (text: string, doneKey?: CopyDoneKey) => void {
  const { t } = useTranslation('databases')
  return useCallback(
    (text, doneKey = 'viewer.grid.copied') => {
      void copyText(text, undefined, { title: t(doneKey) })
    },
    [t],
  )
}
