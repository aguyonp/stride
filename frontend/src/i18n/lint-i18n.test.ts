// The i18n lint (issue #119) is a script, so its own correctness is pinned here: every rule must
// fire on a literal and stay quiet on a translated string, a brand, a unit or a comparison. The
// last test walks `src/` and requires zero violation, so `npm test` fails as loudly as CI does.

import { describe, expect, it } from 'vitest'
import { allowedText, readSource } from '../../scripts/lint-i18n.mjs'

const texts = (source: string) => readSource(source).map((v) => v.text)

describe('lint i18n — rule 1, JSX text', () => {
  it('reports text written between tags', () => {
    expect(texts(`const a = <p>Envoyer vers Garmin</p>`)).toEqual(['Envoyer vers Garmin'])
  })

  it('accepts a call to t() and a fragment holding translated text', () => {
    expect(texts(`const a = <p>{t('plan.send')}</p>`)).toEqual([])
    expect(texts(`const a = <>{ok ? <span>{t('a.b')}</span> : null}</>`)).toEqual([])
  })

  it('reports a literal hidden inside braces', () => {
    expect(texts(`const a = <p>{'Envoyé'}</p>`)).toEqual(['Envoyé'])
  })

  it('ignores a newline literal', () => {
    expect(texts(`const a = <p>{'\\n'}</p>`)).toEqual([])
  })
})

describe('lint i18n — rule 2, attributes', () => {
  it('reports a literal on an attribute that reaches the user', () => {
    expect(texts(`const a = <Field label="Envoyer" />`)).toEqual(['Envoyer'])
    expect(texts(`const a = <button aria-label={'Supprimer'} />`)).toEqual(['Supprimer'])
    expect(texts(`const a = <input placeholder="Nom" />`)).toEqual(['Nom'])
  })

  it('accepts a translated attribute and an attribute nobody reads', () => {
    expect(texts(`const a = <Field label={t('a.b')} />`)).toEqual([])
    expect(texts(`const a = <div className="Envoyer" data-x="Envoyer" />`)).toEqual([])
  })
})

describe('lint i18n — rules 3 and 4, toast and tDyn fallback', () => {
  it('reports toast copy', () => {
    expect(texts(`toast({ title: 'Séance envoyée', description: t('a.b') })`)).toEqual(['title="Séance envoyée"'])
  })

  it('reports a French fallback passed to tDyn', () => {
    expect(texts(`const s = tDyn('a.' + k, {}, 'Inconnu')`)).toEqual(['Inconnu'])
    expect(texts(`const s = tDyn('a.' + k, {}, t('a.unknown'))`)).toEqual([])
  })
})

describe('lint i18n — what must never be reported', () => {
  it('does not mistake a comparison or a generic for JSX', () => {
    expect(texts(`const a = x < y && y > z`)).toEqual([])
    expect(texts(`const f = <T,>(v: T) => v`)).toEqual([])
    expect(texts(`if (a < b) return 'Envoyer'`)).toEqual([]) // a plain string is not UI text
  })

  it('accepts brands, units and values', () => {
    for (const ok of ['Garmin Connect', 'Strava', '2 × 20 min · 148 bpm', 'km/h', '10 g', 'Z2', '12/12/2026']) {
      expect(allowedText(ok), ok).toBe(true)
    }
    for (const ko of ['Envoyer', 'Aucune source', 'Bilan du jour', 'D', 'G', 'Training Readiness']) {
      expect(allowedText(ko), ko).toBe(false)
    }
  })

  it('accepts the documented format hints and examples', () => {
    for (const ok of ['m:ss', 'stride-backups', 'fr-par', '⌘K / Ctrl+K']) {
      expect(allowedText(ok), ok).toBe(true)
    }
  })
})

describe('lint i18n — the repository', () => {
  it('has no violation left', () => {
    // Raw sources through Vite (no node builtins: this file is typechecked with the app config).
    const sources = import.meta.glob('../**/*.{ts,tsx}', { query: '?raw', import: 'default', eager: true }) as Record<string, string>
    const skipped = /\.test\.tsx?$|\.spec\.tsx?$|\/mocks\/|\/test\/|\/i18n\/(fr|en)(\/|\.|$)/
    const rows = Object.entries(sources)
      .filter(([file]) => !skipped.test(file))
      .flatMap(([file, source]) => readSource(source).map((v) => `${file}:${v.line} ${v.text}`))

    expect(rows).toEqual([])
  })
})
