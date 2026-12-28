import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from '@/components/ui/toast'
import { copyText } from '@/lib/clipboard'
import { ApiError, readErrorMessage } from '../lib/apiError'

async function fetchAgentContext(appName: string): Promise<string> {
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/agent-context`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `agent context failed: ${res.status}`),
    )
  }
  return ((await res.json()) as { markdown: string }).markdown
}

export function useCopyAgentContext(appName: string) {
  const { t } = useTranslation('appOverview')
  const [pending, setPending] = useState(false)
  const copy = () => {
    setPending(true)
    fetchAgentContext(appName)
      .then((markdown) =>
        copyText(markdown, undefined, { title: t('agentContext.copied') }),
      )
      .catch((e: Error) =>
        toast.add({
          title: t('agentContext.failed'),
          description: e.message,
          type: 'error',
        }),
      )
      .finally(() => setPending(false))
  }
  return { copy, pending }
}

// ref: a71b9b5b9792
