import { create } from '@bufbuild/protobuf'
import { expect, test } from 'vite-plus/test'

import { SelectedQualityDefinitionSchema } from '@/gen/armadarr/v1/profiles_pb'

import { overrideText, parseRatio, parseSize, putSize } from './size-input'

test('reads a size as a number, empty as no override, and unlimited only for preferred and max', () => {
  expect(parseSize('min', ' 12.5 ')).toEqual({ ok: true, value: 12.5 })
  expect(parseSize('max', '0')).toEqual({ ok: true, value: 0 })
  expect(parseSize('preferred', '')).toEqual({ ok: true, value: undefined })
  expect(parseSize('max', 'Unlimited')).toEqual({ ok: true, value: 'unlimited' })
  expect(parseSize('min', 'unlimited')).toEqual({ ok: false })
  for (const text of ['abc', '-1', '1,5', '1e3', '.5']) {
    expect(parseSize('preferred', text)).toEqual({ ok: false })
  }
})

test('reads a preferred ratio from 0 to 1, or empty for none', () => {
  expect(parseRatio('')).toEqual({ ok: true, value: undefined })
  expect(parseRatio('0')).toEqual({ ok: true, value: 0 })
  expect(parseRatio('0.5')).toEqual({ ok: true, value: 0.5 })
  expect(parseRatio('1')).toEqual({ ok: true, value: 1 })
  expect(parseRatio('1.5')).toEqual({ ok: false })
  expect(parseRatio('half')).toEqual({ ok: false })
})

test('stores an override per quality, with unlimited as its own case, and drops an override left empty', () => {
  const none = create(SelectedQualityDefinitionSchema, { type: 'sqp-streaming' })
  const edited = putSize(putSize(putSize(none, 'WEBDL-1080p', 'min', 0), 'WEBDL-1080p', 'preferred', 'unlimited'), 'WEBDL-1080p', 'max', 60)
  const [override] = edited.qualities
  expect(override).toMatchObject({
    max: { limit: { case: 'value', value: 60 } },
    min: 0,
    name: 'WEBDL-1080p',
    preferred: { limit: { case: 'unlimited' } },
  })
  expect(overrideText(override, 'min')).toBe('0')
  expect(overrideText(override, 'preferred')).toBe('unlimited')
  expect(overrideText(override, 'max')).toBe('60')
  expect(overrideText(undefined, 'max')).toBe('')

  const cleared = putSize(
    putSize(putSize(edited, 'WEBDL-1080p', 'min', undefined), 'WEBDL-1080p', 'preferred', undefined),
    'WEBDL-1080p',
    'max',
    undefined
  )
  expect(cleared.qualities).toEqual([])
})
