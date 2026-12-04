import { create } from '@bufbuild/protobuf'

import {
  QualitySizeLimitSchema,
  QualitySizeOverrideSchema,
  SelectedQualityDefinitionSchema,
  UnlimitedQualitySizeSchema,
} from '@/gen/armadarr/v1/profiles_pb'
import type { QualitySizeLimit, QualitySizeOverride, SelectedQualityDefinition } from '@/gen/armadarr/v1/profiles_pb'

export type SizeField = 'max' | 'min' | 'preferred'
type SizeValue = number | 'unlimited'

const number = /^\d+(?:\.\d+)?$/

/** An empty text is no override. Only preferred and max may be `unlimited`. */
export const parseSize = (field: SizeField, text: string): { ok: false } | { ok: true; value: SizeValue | undefined } => {
  const trimmed = text.trim()
  if (trimmed === '') {
    return { ok: true, value: undefined }
  }
  if (field !== 'min' && trimmed.toLowerCase() === 'unlimited') {
    return { ok: true, value: 'unlimited' }
  }
  return number.test(trimmed) ? { ok: true, value: Number(trimmed) } : { ok: false }
}

/** An empty text is no ratio. */
export const parseRatio = (text: string): { ok: false } | { ok: true; value: number | undefined } => {
  const trimmed = text.trim()
  if (trimmed === '') {
    return { ok: true, value: undefined }
  }
  return number.test(trimmed) && Number(trimmed) <= 1 ? { ok: true, value: Number(trimmed) } : { ok: false }
}

const numberOf = (value: SizeValue | undefined) => (value === 'unlimited' ? undefined : value)

const limitOf = (value: SizeValue | undefined) => {
  if (value === undefined) {
    return undefined
  }
  return create(QualitySizeLimitSchema, {
    limit: value === 'unlimited' ? { case: 'unlimited', value: create(UnlimitedQualitySizeSchema) } : { case: 'value', value },
  })
}

/** Sets one field of a quality's override, and drops the override once every field is unset. */
export const putSize = (definition: SelectedQualityDefinition, name: string, field: SizeField, value: SizeValue | undefined) => {
  const current = definition.qualities.find((quality) => quality.name === name) ?? create(QualitySizeOverrideSchema, { name })
  const next = create(QualitySizeOverrideSchema, { ...current, [field]: field === 'min' ? numberOf(value) : limitOf(value) })
  const empty = next.min === undefined && next.preferred === undefined && next.max === undefined
  const others = definition.qualities.filter((quality) => quality.name !== name)
  if (empty) {
    return create(SelectedQualityDefinitionSchema, { ...definition, qualities: others })
  }
  const exists = definition.qualities.some((quality) => quality.name === name)
  const qualities = exists ? definition.qualities.map((quality) => (quality.name === name ? next : quality)) : [...others, next]
  return create(SelectedQualityDefinitionSchema, { ...definition, qualities })
}

const limitText = (limit: QualitySizeLimit | undefined) => {
  switch (limit?.limit.case) {
    case 'unlimited': {
      return 'unlimited'
    }
    case 'value': {
      return String(limit.limit.value)
    }
    default: {
      return ''
    }
  }
}

/** What the override's field shows in its input, empty when the field follows the guide. */
export const overrideText = (override: QualitySizeOverride | undefined, field: SizeField) => {
  if (field !== 'min') {
    return limitText(override?.[field])
  }
  return override?.min === undefined ? '' : String(override.min)
}
