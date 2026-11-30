import { getLang } from '../i18n'

/** Demo-only text: the UI language decides the seed copy, just like translated UI strings. */
export function mockText(fr: string, en: string): string {
  return getLang() === 'fr' ? fr : en
}
