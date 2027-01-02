// Circle SVGs are loaded as URLs, not React components: the Spanish component alone is about 90 kB
// because it embeds every shape, while its circle file is 2 kB.
import us from '@thesvg/flags/svg/circle/us.svg?url'
import gb from '@thesvg/flags/svg/circle/gb.svg?url'
import de from '@thesvg/flags/svg/circle/de.svg?url'
import es from '@thesvg/flags/svg/circle/es.svg?url'
import fr from '@thesvg/flags/svg/circle/fr.svg?url'
import br from '@thesvg/flags/svg/circle/br.svg?url'
import cn from '@thesvg/flags/svg/circle/cn.svg?url'
import jp from '@thesvg/flags/svg/circle/jp.svg?url'
import ru from '@thesvg/flags/svg/circle/ru.svg?url'
import flagZa from '@thesvg/flags/svg/circle/za.svg?url&no-inline'
import flagSa from '@thesvg/flags/svg/circle/sa.svg?url&no-inline'
import flagEsCt from '@thesvg/flags/svg/circle/es-ct.svg?url&no-inline'
import flagCz from '@thesvg/flags/svg/circle/cz.svg?url&no-inline'
import flagDk from '@thesvg/flags/svg/circle/dk.svg?url&no-inline'
import flagGr from '@thesvg/flags/svg/circle/gr.svg?url&no-inline'
import flagFi from '@thesvg/flags/svg/circle/fi.svg?url&no-inline'
import flagIl from '@thesvg/flags/svg/circle/il.svg?url&no-inline'
import flagHu from '@thesvg/flags/svg/circle/hu.svg?url&no-inline'
import flagIt from '@thesvg/flags/svg/circle/it.svg?url&no-inline'
import flagKr from '@thesvg/flags/svg/circle/kr.svg?url&no-inline'
import flagNl from '@thesvg/flags/svg/circle/nl.svg?url&no-inline'
import flagNo from '@thesvg/flags/svg/circle/no.svg?url&no-inline'
import flagPl from '@thesvg/flags/svg/circle/pl.svg?url&no-inline'
import flagPt from '@thesvg/flags/svg/circle/pt.svg?url&no-inline'
import flagRo from '@thesvg/flags/svg/circle/ro.svg?url&no-inline'
import flagRs from '@thesvg/flags/svg/circle/rs.svg?url&no-inline'
import flagSe from '@thesvg/flags/svg/circle/se.svg?url&no-inline'
import flagTr from '@thesvg/flags/svg/circle/tr.svg?url&no-inline'
import flagUa from '@thesvg/flags/svg/circle/ua.svg?url&no-inline'
import flagVn from '@thesvg/flags/svg/circle/vn.svg?url&no-inline'
import flagTw from '@thesvg/flags/svg/circle/tw.svg?url&no-inline'

export interface LanguageFlag {
  /** Circle flag image URL. */
  flag: string
  /** The language written in itself. */
  native: string
  /** The language in English, shown as the muted second line. */
  english: string
}

// `en` is US English (the default) and en-GB the British overlay, each with its own flag.
// A new language is one line here plus its code in i18n/supported.ts.
export const LANGUAGE_FLAGS: Record<string, LanguageFlag> = {
  en: { flag: us, native: 'English (US)', english: 'English (United States)' },
  'en-GB': {
    flag: gb,
    native: 'English (UK)',
    english: 'English (United Kingdom)',
  },
  es: { flag: es, native: 'Español', english: 'Spanish' },
  de: { flag: de, native: 'Deutsch', english: 'German' },
  fr: { flag: fr, native: 'Français', english: 'French' },
  'pt-BR': {
    flag: br,
    native: 'Português (Brasil)',
    english: 'Portuguese (Brazil)',
  },
  ja: { flag: jp, native: '日本語', english: 'Japanese' },
  'zh-CN': { flag: cn, native: '中文 (简体)', english: 'Chinese (Simplified)' },
  ru: { flag: ru, native: 'Русский', english: 'Russian' },
  af: { flag: flagZa, native: 'Afrikaans', english: 'Afrikaans' },
  ar: { flag: flagSa, native: 'العربية', english: 'Arabic' },
  ca: { flag: flagEsCt, native: 'Català', english: 'Catalan' },
  cs: { flag: flagCz, native: 'Čeština', english: 'Czech' },
  da: { flag: flagDk, native: 'Dansk', english: 'Danish' },
  el: { flag: flagGr, native: 'Ελληνικά', english: 'Greek' },
  fi: { flag: flagFi, native: 'Suomi', english: 'Finnish' },
  he: { flag: flagIl, native: 'עברית', english: 'Hebrew' },
  hu: { flag: flagHu, native: 'Magyar', english: 'Hungarian' },
  it: { flag: flagIt, native: 'Italiano', english: 'Italian' },
  ko: { flag: flagKr, native: '한국어', english: 'Korean' },
  nl: { flag: flagNl, native: 'Nederlands', english: 'Dutch' },
  no: { flag: flagNo, native: 'Norsk', english: 'Norwegian' },
  pl: { flag: flagPl, native: 'Polski', english: 'Polish' },
  'pt-PT': {
    flag: flagPt,
    native: 'Português (Portugal)',
    english: 'Portuguese (Portugal)',
  },
  ro: { flag: flagRo, native: 'Română', english: 'Romanian' },
  sr: { flag: flagRs, native: 'Српски', english: 'Serbian' },
  sv: { flag: flagSe, native: 'Svenska', english: 'Swedish' },
  tr: { flag: flagTr, native: 'Türkçe', english: 'Turkish' },
  uk: { flag: flagUa, native: 'Українська', english: 'Ukrainian' },
  vi: { flag: flagVn, native: 'Tiếng Việt', english: 'Vietnamese' },
  'zh-TW': {
    flag: flagTw,
    native: '中文 (繁體)',
    english: 'Chinese (Traditional)',
  },
}

export function languageFlag(code: string): LanguageFlag | undefined {
  return LANGUAGE_FLAGS[code]
}
