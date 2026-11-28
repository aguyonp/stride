#!/usr/bin/env node
// Lint i18n (issue #119): a component must not print a literal string — the French one would leak
// into the English interface and CI would stay green. The dictionaries are already checked for key
// parity (`i18n.test.ts`); this guards the code that *consumes* them.
//
// No dependency, no ESLint, no baseline: `typescript` 7 (the native compiler) no longer ships the
// classic JS AST API (`ts.createSourceFile`), so the scan below is a small JSX-aware reader built
// on the source text. It only ever reports text it is *sure* to have read as JSX: a candidate
// element that does not close properly is discarded and the `<` stays an operator, so a comparison
// or a generic can never produce a false positive.
//
//   npm run lint:i18n            # 0 violations = exit 0, otherwise a file:line report and exit 1
//
// Strict by design: no baseline, no `i18n-lint: disable` comment. A string is either translated or
// a documented exception in ALLOWED below.

import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, relative, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = join(dirname(fileURLToPath(import.meta.url)), '..')
const SOURCE_DIRS = ['src']

/** Test files, mocks, harness and the dictionaries themselves are not UI code. */
const EXCLUDED = [
  /\.test\.tsx?$/,
  /\.spec\.tsx?$/,
  /(^|\/)mocks\//,
  /(^|\/)test\//,
  /(^|\/)i18n\/(fr|en)(\/|\.|$)/,
  /(^|\/)i18n\/i18n\.test\.ts$/,
]

/**
 * Attributes whose value reaches the user, as JSX. `aria-label` and its camelCase alias are both
 * used. Adding a name here is the intended way to widen the rule.
 */
const ATTRIBUTES = new Set([
  'title',
  'alt',
  'label',
  'hint',
  'description',
  'placeholder',
  'aria-label',
  'ariaLabel',
  'aria-description',
  'aria-placeholder',
])

/** Object fields read as text by the toast API. */
const TOAST_FIELDS = new Set(['title', 'description', 'message'])

/**
 * Allowed tokens — brands, units, technical abbreviations. Compared lower-cased, one word at a
 * time: a string passes when nothing is left once its allowed words, numbers and punctuation are
 * removed ("Garmin Connect", "2 × 20 min", "km/h", "± 5 %"). Anything else is UI text and needs a
 * key in `fr` and `en`.
 */
const ALLOWED = new Set(
  [
    // Brands and products (never translated).
    'stride', 'garmin', 'connect', 'strava', 'github', 'coros', 'polar', 'suunto', 'wahoo', 'zwift',
    'apple', 'google', 'android', 'ios', 'gemini', 'anthropic', 'claude', 'openai', 'mistral',
    'deepseek', 'groq', 'ollama', 'openrouter', 'telegram', 'discord',
    // File formats, protocols, technical abbreviations.
    'fit', 'tcx', 'gpx', 'md', 'csv', 'json', 'pdf', 'png', 'svg', 'spm', 'gap', 'gct', 'bb',
    'http', 'https', 'url', 'uri', 'api', 'id', 'uuid', 'sha', 'oauth', 'oauth1', 'oauth2', 'sso',
    'mfa', 'csrf', 'pkce', 'pem', 'aes', 'gcm', 'ip', 'dns', 'tls', 'cet', 'utc', 'ftp', 's3',
    'endpoint', 'bucket', 'com', 'ctrl', 'cmd', 'esc', 'shift', 'alt', 'tab', 'enter', 'ok',
    // Multi-letter units and training metrics (safe on their own).
    'lthr', 'hrv', 'tss', 'ctl', 'atl', 'rpe', 'vo2', 'vo2max', 'bpm', 'rpm', 'wkg',
    'km', 'cm', 'mm', 'kg', 'min', 'ms', 'kw', 'ml', 'kcal', 'kj', 'h',
    // Bare identifiers that show up as punctuation in labels.
    'vs', 'x', 'z',
  ].map((s) => s.toLowerCase()),
)

/**
 * Single-letter units: allowed only when a number comes right before them ("10 g", "3 m"), so a
 * lone "D" or "G" — the French droite/gauche of the body map — is still reported as UI text.
 */
const UNITS_AFTER_NUMBER = new Set(['g', 'm', 's', 'l', 'w', 'd', 'j'])

/** Strings that are themselves an allowed phrase (compared on the cleaned, lower-cased text). */
const ALLOWED_PHRASES = new Set(['garmin connect', 'garmin connect web', 'personal api key', 'stride'])

/**
 * Strings that are *values*, not copy: input-format hints and example values. Listed verbatim so a
 * future example has to be added on purpose.
 */
const ALLOWED_STRINGS = new Set([
  'm:ss', // duration input mask
  'm', // distance input hint
  'https://s3.fr-par.scw.cloud', // S3 endpoint example
  'fr-par', // region example
  'stride-backups', // bucket example
  '⌘K / Ctrl+K', // keyboard shortcut
])

const KIND_LABEL = {
  jsxText: 'text',
  attribute: 'attribute',
  toast: 'toast',
  tDyn: 'tDyn fallback',
}

// ---------------------------------------------------------------- text helpers

/** Tokens of a string: letters and digits only, everything else is punctuation. */
function words(text) {
  return text
    .replace(/&[a-z]+;|&#\d+;/gi, ' ')
    .match(/[\p{L}]+|\d+/gu) ?? []
}

/**
 * True when the text carries no UI copy: every word is an allowed brand/abbreviation, or a
 * single-letter unit right after a number ("2 × 20 min", "km/h", "10 g").
 */
function allowedText(text) {
  if (ALLOWED_STRINGS.has(text.replace(/\s+/g, ' ').trim())) return true
  const tokens = words(text)
  if (tokens.length === 0) return true
  if (ALLOWED_PHRASES.has(tokens.join(' ').toLowerCase())) return true
  let afterNumber = false
  for (const token of tokens) {
    if (/^\d+$/.test(token)) {
      afterNumber = true
      continue
    }
    const low = token.toLowerCase()
    if (!ALLOWED.has(low) && !(afterNumber && UNITS_AFTER_NUMBER.has(low))) return false
    afterNumber = false
  }
  return true
}

const excerpt = (text, max = 70) => {
  const one = text.replace(/\s+/g, ' ').trim()
  return one.length > max ? `${one.slice(0, max - 1)}…` : one
}

// ---------------------------------------------------------------- the reader

const IDENT_START = /[A-Za-z_$]/
const IDENT_PART = /[\w$]/

/**
 * Walks a source file and returns the violations it can prove.
 *
 * `code(i)` reads code until an optional closing brace; `jsx(i)` reads one element. Both return
 * `null` when their input does not parse, which is how a `<` that is really a comparison operator
 * (or a generic parameter list) is put back.
 */
function readSource(text) {
  const lineStarts = [0]
  for (let i = 0; i < text.length; i++) if (text[i] === '\n') lineStarts.push(i + 1)
  const lineOf = (pos) => {
    let lo = 0
    let hi = lineStarts.length - 1
    while (lo < hi) {
      const mid = (lo + hi + 1) >> 1
      if (lineStarts[mid] <= pos) lo = mid
      else hi = mid - 1
    }
    return lo + 1
  }
  const issue = (kind, pos, value, label) => ({
    kind,
    line: lineOf(pos),
    text: label ? `${label}="${value}"` : value,
  })

  /** Skips a quoted string; returns the index just past its closing quote. */
  function skipQuoted(i, quote) {
    let j = i + 1
    while (j < text.length) {
      if (text[j] === '\\') j += 2
      else if (text[j] === quote) return { end: j + 1, value: text.slice(i + 1, j) }
      else if (text[j] === '\n' && quote !== '`') return { end: j, value: text.slice(i + 1, j) }
      else j++
    }
    return { end: text.length, value: text.slice(i + 1) }
  }

  /** Violations found inside a `${ … }` expression while a template literal is skipped. */
  const templateViolations = []

  /** Skips a template literal, including `${ … }` expressions (which may hold JSX). */
  function skipTemplate(i) {
    let j = i + 1
    while (j < text.length) {
      const c = text[j]
      if (c === '\\') j += 2
      else if (c === '`') return j + 1
      else if (c === '$' && text[j + 1] === '{') {
        const inner = code(j + 2, true)
        if (inner) templateViolations.push(...inner.violations)
        j = inner ? inner.end : text.length
      } else j++
    }
    return j
  }

  function skipComment(i) {
    if (text[i + 1] === '/') {
      const nl = text.indexOf('\n', i)
      return nl === -1 ? text.length : nl + 1
    }
    const close = text.indexOf('*/', i + 2)
    return close === -1 ? text.length : close + 2
  }

  /** Last meaningful character before `i`, used to tell JSX from a comparison. */
  function previousSignificant(i) {
    let j = i - 1
    while (j >= 0 && /\s/.test(text[j])) j--
    return j >= 0 ? text[j] : ''
  }

  /** A `<` opens JSX after an operator, an opening brace or `return`, never after an operand. */
  function jsxStart(i) {
    const prev = previousSignificant(i)
    if (prev === '') return true
    if ('(=,;:?{[&|!+*%^~<>\n'.includes(prev)) return true
    if (prev === 'n' || prev === 'e') {
      const word = text.slice(Math.max(0, i - 10), i).match(/(\w+)\s*$/)
      if (word && ['return', 'default', 'yield', 'case', 'else', 'do'].includes(word[1])) return true
    }
    return false
  }

  // ------------------------------------------------------------ JSX

  const skipSpace = (i) => {
    let j = i
    while (j < text.length && /\s/.test(text[j])) j++
    return j
  }

  const readName = (i) => {
    let j = i
    while (j < text.length && /[\w$.:-]/.test(text[j])) j++
    return { end: j, name: text.slice(i, j) }
  }

  /**
   * Reads one JSX element at `i` (`text[i] === '<'`). Returns `{ end, violations }` or `null` when
   * the element does not parse — the caller then treats `<` as an operator, so nothing reported here
   * can come from a comparison.
   */
  function jsxElement(i) {
    const found = []
    let j = i + 1

    // Fragment: <> … </>
    if (text[j] === '>') {
      const inner = jsxChildren(j + 1, null)
      return inner && { end: inner.end, violations: found.concat(inner.violations) }
    }
    if (text[j] === '/') return null

    const tag = readName(j)
    if (!tag.name || !IDENT_START.test(tag.name[0])) return null
    j = tag.end

    // Attributes.
    for (;;) {
      j = skipSpace(j)
      if (j >= text.length) return null
      if (text[j] === '/' && text[j + 1] === '>') return { end: j + 2, violations: found }
      if (text[j] === '>') {
        const inner = jsxChildren(j + 1, tag.name)
        return inner && { end: inner.end, violations: found.concat(inner.violations) }
      }
      if (text[j] === '{') {
        const spread = code(j + 1, true)
        if (!spread) return null
        found.push(...spread.violations)
        j = spread.end
        continue
      }
      const attr = readName(j)
      if (!attr.name || !IDENT_START.test(attr.name[0])) return null
      j = skipSpace(attr.end)
      if (text[j] !== '=') continue
      j = skipSpace(j + 1)
      const valuePos = j
      if (text[j] === '"' || text[j] === "'") {
        const str = skipQuoted(j, text[j])
        if (ATTRIBUTES.has(attr.name) && !allowedText(str.value)) {
          found.push({ kind: 'attribute', pos: valuePos, text: str.value, label: attr.name })
        }
        j = str.end
        continue
      }
      if (text[j] === '{') {
        const expr = code(j + 1, true)
        if (!expr) return null
        found.push(...expr.violations)
        // A literal inside braces (`label={'Envoyer'}`) is still UI text.
        if (ATTRIBUTES.has(attr.name)) {
          const literal = onlyLiteral(expr)
          if (literal !== null && !allowedText(literal)) {
            found.push({ kind: 'attribute', pos: valuePos, text: literal, label: attr.name })
          }
        }
        j = expr.end
        continue
      }
      return null // a bare attribute value is not JSX we understand
    }
  }

  /** When a `{ … }` expression holds nothing but a string literal, return it. */
  function onlyLiteral(expr) {
    const body = expr.body.trim()
    const literal = /^(['"])((?:\\.|(?!\1).)*)\1$/s.exec(body)
    if (!literal) return null
    // '\n' is a newline, not copy.
    if (literal[2].startsWith('\\')) return null
    return literal[2]
  }

  /**
   * Reads JSX children until the closing tag of `name` (`null` for a fragment). Text between tags is
   * user-visible: that is rule 1.
   */
  function jsxChildren(i, name) {
    const found = []
    let j = i
    let pendingStart = i
    const flushText = (end) => {
      const value = text.slice(pendingStart, end)
      if (!allowedText(value)) found.push({ kind: 'jsxText', pos: pendingStart, text: value })
    }

    while (j < text.length) {
      if (text[j] === '<') {
        flushText(j)
        if (text[j + 1] === '/') {
          let k = j + 2
          if (text[k] === '>') return name === null ? { end: k + 1, violations: found } : null
          const closing = readName(k)
          if (!closing.name || closing.name !== name) return null
          k = skipSpace(closing.end)
          if (text[k] !== '>') return null
          return { end: k + 1, violations: found }
        }
        const child = jsxElement(j)
        if (!child) return null
        found.push(...child.violations)
        j = child.end
        pendingStart = j
        continue
      }
      if (text[j] === '{') {
        flushText(j)
        const expr = code(j + 1, true)
        if (!expr) return null
        found.push(...expr.violations)
        const literal = onlyLiteral(expr)
        // `<p>{'Envoyer'}</p>` is the same violation as plain text.
        if (literal !== null && !allowedText(literal)) {
          found.push({ kind: 'jsxText', pos: expr.start, text: literal })
        }
        j = expr.end
        pendingStart = j
        continue
      }
      j++
    }
    return null
  }

  // ------------------------------------------------------------ code

  /**
   * Reads code from `i`. With `stopAtBrace`, stops on the `}` that closes the enclosing brace (a JSX
   * expression container or a block) and returns its index past it.
   */
  function code(i, stopAtBrace) {
    const start = i
    const found = []
    let j = i
    while (j < text.length) {
      const c = text[j]
      if (c === '/' && text[j + 1] === '/') {
        j = skipComment(j)
        continue
      }
      if (c === '/' && text[j + 1] === '*') {
        j = skipComment(j)
        continue
      }
      if (c === '"' || c === "'") {
        j = skipQuoted(j, c).end
        continue
      }
      if (c === '`') {
        j = skipTemplate(j)
        continue
      }
      if (c === '<' && jsxStart(j)) {
        const element = jsxElement(j)
        if (element) {
          found.push(...element.violations)
          j = element.end
          continue
        }
      }
      if (c === '{') {
        const inner = code(j + 1, true)
        if (inner) {
          found.push(...inner.violations)
          j = inner.end
        } else j++
        continue
      }
      if (c === '}' && stopAtBrace) return { start, end: j + 1, body: text.slice(start, j), violations: found }
      if (IDENT_START.test(c) && (j === 0 || !IDENT_PART.test(text[j - 1]))) {
        const word = readName(j)
        if (word.name === 'toast') found.push(...checkToast(word.end))
        else if (word.name === 'tDyn') found.push(...checkTDyn(word.end))
        j = word.end
        continue
      }
      j++
    }
    return stopAtBrace ? null : { start, end: text.length, body: text.slice(start), violations: found }
  }

  /** Rule 3: `toast({ title: '…', description: '…' })`. */
  function checkToast(i) {
    const rows = []
    let j = skipSpace(i)
    if (text[j] !== '(') return rows
    j = skipSpace(j + 1)
    if (text[j] !== '{') return rows
    const object = code(j + 1, true)
    if (!object) return rows
    const fieldRe = /(?:^|[,{\s])['"]?(title|description|message)['"]?\s*:\s*(['"])((?:\\.|(?!\2).)*)\2/gs
    let match
    while ((match = fieldRe.exec(object.body))) {
      const [, field, , value] = match
      if (!TOAST_FIELDS.has(field) || !value.trim() || allowedText(value)) continue
      const offset = object.start + 1 + match.index + match[0].indexOf(match[2] + value)
      rows.push(issue('toast', offset, value, field))
    }
    return rows
  }

  /** Rule 4: `tDyn(key, params, 'texte français')` — the third argument is a fallback. */
  function checkTDyn(i) {
    let j = skipSpace(i)
    if (text[j] !== '(') return []
    const args = []
    let k = j + 1
    let depth = 0
    let argStart = k
    while (k < text.length) {
      const c = text[k]
      if (c === '"' || c === "'") {
        k = skipQuoted(k, c).end
        continue
      }
      if (c === '`') {
        k = skipTemplate(k)
        continue
      }
      if (c === '/' && (text[k + 1] === '/' || text[k + 1] === '*')) {
        k = skipComment(k)
        continue
      }
      if (c === '(' || c === '[' || c === '{') depth++
      if (c === ')' || c === ']' || c === '}') {
        if (depth === 0 && c === ')') {
          args.push(text.slice(argStart, k))
          break
        }
        depth--
      }
      if (c === ',' && depth === 0) {
        args.push(text.slice(argStart, k))
        argStart = k + 1
      }
      k++
    }
    const fallback = (args[2] ?? '').trim()
    if (!fallback) return []
    const literal = /^(['"])((?:\\.|(?!\1).)*)\1$/s.exec(fallback)
    if (!literal) return []
    const value = literal[2]
    if (!value.trim() || allowedText(value)) return []
    const offset = j + 1 + (args[0] ?? '').length + 1 + (args[1] ?? '').length + 1 + fallback.indexOf(value)
    return [issue('tDyn', offset, value)]
  }

  const result = code(0, false)
  const rows = [...(result ? result.violations : []), ...templateViolations]
  return rows
    .map((v) => ({ kind: v.kind, line: v.line ?? lineOf(v.pos), text: v.text, label: v.label }))
    .sort((a, b) => a.line - b.line)
}

// ---------------------------------------------------------------- main

function walk(dir) {
  const out = []
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry)
    const stat = statSync(full)
    if (stat.isDirectory()) out.push(...walk(full))
    else if (/\.tsx?$/.test(entry)) out.push(full)
  }
  return out
}

const rel = (file) => relative(ROOT, file).split(sep).join('/')
const excluded = (file) => EXCLUDED.some((re) => re.test(rel(file)))

function main() {
  const files = SOURCE_DIRS.flatMap((dir) => walk(join(ROOT, dir))).filter((f) => !excluded(f))
  const rows = []

  for (const file of files) {
    for (const v of readSource(readFileSync(file, 'utf8'))) {
      rows.push({
        file: rel(file),
        line: v.line,
        kind: v.kind,
        text: v.label ? `${v.label}="${v.text}"` : v.text,
      })
    }
  }

  rows.sort((a, b) => a.file.localeCompare(b.file) || a.line - b.line)

  if (rows.length > 0) {
    for (const row of rows) {
      console.error(`${row.file}:${row.line}  ${KIND_LABEL[row.kind].padEnd(13)} « ${excerpt(row.text)} »`)
    }
    console.error('')
    console.error('Every row above is user-visible text with no dictionary entry. Fix it with')
    console.error("  text / attribute             → {t('namespace.key')} (tx() when it takes nodes)")
    console.error("  toast({ title|description }) → toast({ title: t('…') })")
    console.error('  tDyn fallback                → a real key, or drop the fallback')
    console.error('A brand, unit or technical abbreviation belongs in ALLOWED (scripts/lint-i18n.mjs).')
    console.error('')
  }

  console.log(`i18n lint — ${files.length} files checked, violations: ${rows.length}`)
  process.exit(rows.length === 0 ? 0 : 1)
}

// `npm run lint:i18n` prints the report; the unit tests import `readSource` instead.
if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) main()

export { allowedText, readSource }
