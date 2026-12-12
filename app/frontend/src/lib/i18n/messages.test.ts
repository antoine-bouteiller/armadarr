import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

import { expect, test } from 'vite-plus/test'

import { m } from '@/lib/paraglide/messages'

const messagesDir = fileURLToPath(new URL('../../../messages', import.meta.url))

const read = (path: string) => {
  const parsed: unknown = JSON.parse(readFileSync(path, 'utf8'))
  if (typeof parsed !== 'object' || parsed === null) {
    throw new Error(`${path} does not hold an object`)
  }
  return Object.entries(parsed).filter(([key]) => key !== '$schema')
}

const declarationsOf = (variant: unknown): unknown[] =>
  typeof variant === 'object' && variant !== null && 'declarations' in variant && Array.isArray(variant.declarations) ? variant.declarations : []

/** The inputs a message declares, or reads as `{name}` placeholders. */
const inputsOf = (message: unknown) => {
  if (typeof message === 'string') {
    return [...message.matchAll(/(?<!\\)\{(?<input>\w+)\}/gu)].map((match) => match.groups?.['input'] ?? '').toSorted()
  }
  const variants: unknown[] = Array.isArray(message) ? message : []
  const declared = variants
    .flatMap(declarationsOf)
    .filter((declaration) => typeof declaration === 'string' && declaration.startsWith('input '))
    .map((declaration) => String(declaration).slice('input '.length))
  return [...new Set(declared)].toSorted()
}

const signatures = (path: string) => Object.fromEntries(read(path).map(([key, message]) => [key, inputsOf(message)]))

const localeDirs = (dir: string): string[] => [
  dir,
  ...readdirSync(dir, { withFileTypes: true })
    .filter((entry) => entry.isDirectory())
    .flatMap((entry) => localeDirs(join(dir, entry.name))),
]

test.each(localeDirs(messagesDir))('%s declares the same keys and inputs in en.json and fr.json', (dir) => {
  expect(signatures(join(dir, 'fr.json'))).toStrictEqual(signatures(join(dir, 'en.json')))
})

test.each(localeDirs(messagesDir))('%s has no variants that match a missing input', (dir) => {
  for (const locale of ['en', 'fr']) {
    const matches = read(join(dir, `${locale}.json`)).flatMap(([key, message]) => {
      const variants: unknown[] = Array.isArray(message) ? message : []
      return variants.flatMap((variant) => {
        if (typeof variant !== 'object' || variant === null || !('match' in variant) || typeof variant.match !== 'object' || variant.match === null) {
          return []
        }
        return Object.keys(variant.match)
          .filter((selector) => selector.includes('\0'))
          .map((selector) => ({ key, selector }))
      })
    })
    expect(matches, locale).toStrictEqual([])
  }
})

test('inputsOf tells placeholders and declared inputs apart from escaped braces', () => {
  expect(inputsOf(String.raw`Delete {name} at \{path\}`)).toStrictEqual(['name'])
  expect(inputsOf([{ declarations: ['input count', 'local countPlural = count: plural'] }])).toStrictEqual(['count'])
})

test('a count selects its plural form per locale', () => {
  expect(m.library_episode_count({ count: 0 }, { locale: 'fr' })).toBe('0 épisode')
  expect(m.library_episode_count({ count: 2 }, { locale: 'fr' })).toBe('2 épisodes')
  expect(m.library_episode_count({ count: 0 }, { locale: 'en' })).toBe('0 episodes')
  expect(m.library_episode_count({ count: 1 }, { locale: 'en' })).toBe('1 episode')
})
