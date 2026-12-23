import type { DiagnoseFix } from '../../queries/domainDiagnose'

const ACCOUNT_SENTENCE = /\s*Your connected .+? account can create it\.?/

// The server words the connected-account sentence for any provider; keep it
// only when the zone is known to be managed by that account.
export function fixSummary(fix: DiagnoseFix, neutral: string): string {
  if (fix.zone_managed || !ACCOUNT_SENTENCE.test(fix.summary))
    return fix.summary
  return fix.summary.replace(ACCOUNT_SENTENCE, '') + ' ' + neutral
}

// ref: 6a05472f8f99
