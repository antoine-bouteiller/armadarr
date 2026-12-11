import { create } from '@bufbuild/protobuf'
import { expect, test } from 'vite-plus/test'

import { RequestUserSchema } from '@/gen/armadarr/v1/requests_pb'

import { initials, sortedUsers } from './users'

const user = (id: number, email: string) => create(RequestUserSchema, { email, id })

test('users are listed in the order of their email', () => {
  const users = [user(1, 'nina@example.com'), user(2, 'hugo@example.com'), user(3, 'lea@example.com')]

  expect(sortedUsers(users).map(({ email }) => email)).toEqual(['hugo@example.com', 'lea@example.com', 'nina@example.com'])
  expect(users[0]?.email).toBe('nina@example.com')
})

test('an email shows its first two letters as a portrait', () => {
  expect(initials('hugo@example.com')).toBe('HU')
  expect(initials('a@example.com')).toBe('A')
  expect(initials('owner@github')).toBe('OW')
})
