import { expect, test } from 'vite-plus/test'

import { leaveSearch, openedEntry, personEntry, readSearch, resultsEntry, searchHref } from './search-url'

test('the address holds the query and the selected person, and leaves out what is empty', () => {
  expect(searchHref('')).toBe('/discover/search')
  expect(searchHref('dune')).toBe('/discover/search?q=dune')
  expect(searchHref('dune', 7)).toBe('/discover/search?q=dune&person=7')
  expect(searchHref('', 7)).toBe('/discover/search?person=7')
  expect(searchHref('a&b c')).toBe('/discover/search?q=a%26b+c')
})

test('the query and the person are read back from the address', () => {
  expect(readSearch(new URL('http://app/discover/search?q=dune&person=7'))).toEqual({ person: 7, query: 'dune' })
  expect(readSearch(new URL('http://app/discover/search'))).toEqual({ person: undefined, query: '' })
  expect(readSearch(new URL(`http://app${searchHref('a&b c', 12)}`))).toEqual({ person: 12, query: 'a&b c' })
})

test.each(['abc', '0', '-1', '1.5', ''])('a person id of %j is ignored', (person) => {
  expect(readSearch(new URL(`http://app/discover/search?q=dune&person=${person}`)).person).toBeUndefined()
})

test('the page opened from the app counts one entry, and a person adds one more', () => {
  expect(openedEntry).toEqual({ depth: 1 })
  expect(personEntry(openedEntry)).toEqual({ depth: 2, fromResults: true })
})

test('a person chosen on a directly opened page still counts the results entry', () => {
  expect(personEntry(undefined)).toEqual({ depth: 1, direct: true, fromResults: true })
})

test('typing keeps the depth and drops the person marker', () => {
  expect(resultsEntry({ depth: 2, fromResults: true })).toEqual({ depth: 2 })
  expect(resultsEntry({ depth: 1, direct: true, fromResults: true })).toEqual({ depth: 1, direct: true })
})

test('Cancel steps back past every search entry, or goes to Discover from a page opened directly', () => {
  expect(leaveSearch(openedEntry)).toEqual({ back: 1, replaceWithDiscover: false })
  expect(leaveSearch(personEntry(openedEntry))).toEqual({ back: 2, replaceWithDiscover: false })
  expect(leaveSearch(personEntry(undefined))).toEqual({ back: 1, replaceWithDiscover: true })
  expect(leaveSearch(undefined)).toEqual({ back: 0, replaceWithDiscover: true })
})
