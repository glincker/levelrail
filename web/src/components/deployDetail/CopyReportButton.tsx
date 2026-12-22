import { copyText } from '@/lib/clipboard'
import { useEffect, useRef, useState } from 'react'
import { CheckGlassIcon, ClipboardListGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  buildDeployReport,
  type DeployReportInput,
} from '../../lib/deployReport'
import { COPY_FEEDBACK_MS } from '../../lib/copyFeedback'
import { useDeployDetailT } from './useDeployDetailT'

/** CopyReportButton copies a redacted Markdown report; the text is built on click so it is always current. */
export function CopyReportButton({
  getInput,
}: {
  getInput: () => DeployReportInput
}) {
  const { t } = useDeployDetailT()
  const [copied, setCopied] = useState(false)
  const timer = useRef<number | undefined>(undefined)

  useEffect(() => () => window.clearTimeout(timer.current), [])

  const copy = () => {
    void copyText(buildDeployReport(getInput()), () => {
      setCopied(true)
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(() => {
        setCopied(false)
      }, COPY_FEEDBACK_MS)
    })
  }

  return (
    <>
      <Button type="button" variant="outline" size="sm" onClick={copy}>
        {copied ? (
          <CheckGlassIcon size="1.4em" aria-hidden="true" />
        ) : (
          <ClipboardListGlassIcon size="1.4em" aria-hidden="true" />
        )}
        {copied ? t('report.copied') : t('report.copy')}
      </Button>
      {copied ? (
        <span role="status" className="sr-only">
          {t('report.copied')}
        </span>
      ) : null}
    </>
  )
}
