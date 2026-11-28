/** Types for `scripts/lint-i18n.mjs`, imported by the lint's own tests. */
export declare function allowedText(text: string): boolean
export declare function readSource(text: string): {
  kind: 'jsxText' | 'attribute' | 'toast' | 'tDyn'
  line: number
  text: string
  label?: string
}[]
