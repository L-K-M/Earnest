// @vitest-environment jsdom
import {act, cleanup, renderHook} from '@testing-library/react'
import {afterEach, expect, it, vi} from 'vitest'
import {useSidebarPins} from './sidebarPins'

const account = {user_id: 4, principal_id: 7}
const feed = {kind: 'feed', id: 7} as const
const folder = {kind: 'folder', id: 7} as const

afterEach(() => {cleanup(); localStorage.clear(); vi.restoreAllMocks()})

it('keeps pin order on reload and isolates accounts and server restores', () => {
  const mount = () => renderHook(({principal, generation}) => useSidebarPins({...account, principal_id: principal}, generation),
    {initialProps: {principal: 7, generation: 'original'}})
  const first = mount()
  act(() => {
    first.result.current.setPinned!(folder, true)
    first.result.current.setPinned!(feed, true)
    first.result.current.setPinned!(folder, true)
  })
  first.unmount()
  const {result, rerender} = mount()
  expect(result.current.pins).toEqual([folder, feed])
  rerender({principal: 8, generation: 'original'})
  expect(result.current.pins).toEqual([])
  rerender({principal: 7, generation: ''})
  expect(result.current.setPinned).toBeUndefined()
  expect(result.current.pins).toEqual([])
  rerender({principal: 7, generation: 'restored'})
  expect(result.current.pins).toEqual([])
  rerender({principal: 7, generation: 'original'})
  act(() => result.current.setPinned!(folder, false))
  expect(result.current.pins).toEqual([feed])
})

it('reports storage failure without showing an unsaved pin', () => {
  const {result} = renderHook(() => useSidebarPins(account, 'original'))
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota') })
  expect(() => result.current.setPinned!(feed, true)).toThrow('Could not save sidebar pins')
  expect(result.current.pins).toEqual([])
})
