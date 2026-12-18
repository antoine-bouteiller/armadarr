import { create } from '@bufbuild/protobuf'
import { afterEach, expect, test } from 'vite-plus/test'

import { LibrarySubtitleFileSchema, MediaTrackSchema } from '@/gen/armadarr/v1/library_pb'
import { setLocale } from '@/lib/paraglide/runtime'

import { containerLabel, externalSubtitle, languageName, trackFlags, trackText } from './media-format'

afterEach(() => {
  void setLocale('en', { reload: false })
})

const video = create(MediaTrackSchema, { bitDepth: 10, codec: 'hevc', dolbyVisionProfile: 8, height: 2160, kind: 'video', width: 3840 })
const sidecar = create(LibrarySubtitleFileSchema, { forced: true, hearingImpaired: true, language: 'fr', origin: 'provider', path: '/a/b.fr.srt' })

test('describes tracks, flags and subtitles in English', () => {
  expect(trackText(video)).toBe('HEVC · 3840×2160 · 10-bit · Dolby Vision profile 8')
  expect(trackFlags({ default: true, forced: true, hearingImpaired: false })).toEqual(['Default', 'Forced'])
  expect(externalSubtitle(sidecar)).toMatchObject({ flags: ['Forced', 'SDH'], language: 'French', origin: 'Downloaded' })
  expect(languageName('')).toBe('Unknown language')
})

test('names ffprobe demuxer families by their common container', () => {
  expect(containerLabel('mov,mp4,m4a,3gp,3g2,mj2')).toBe('MP4')
  expect(containerLabel('matroska,webm')).toBe('MKV')
  expect(containerLabel('avi')).toBe('avi')
})

test('describes tracks, flags and subtitles in French', () => {
  void setLocale('fr', { reload: false })
  expect(trackText(video)).toBe('HEVC · 3840×2160 · 10 bits · Dolby Vision profil 8')
  expect(trackFlags({ default: true, forced: true, hearingImpaired: false })).toEqual(['Par défaut', 'Forcé'])
  expect(externalSubtitle(sidecar)).toMatchObject({ flags: ['Forcé', 'SME'], language: 'français', origin: 'Téléchargé' })
  expect(languageName('')).toBe('Langue inconnue')
})
