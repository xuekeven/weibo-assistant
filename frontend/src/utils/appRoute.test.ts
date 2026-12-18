import assert from 'node:assert/strict'
import test from 'node:test'
import { appRouteURL, parseAppRoute } from './appRoute.ts'

test('parses group and user deep links with the public base path', () => {
  assert.deepEqual(parseAppRoute('/weibo/group/3', '/weibo/'), { view: 'group', groupId: '3' })
  assert.deepEqual(parseAppRoute('/weibo/group/4761715839862414', '/weibo/'), { view: 'group', groupId: '4761715839862414' })
  assert.deepEqual(parseAppRoute('/weibo/user/1401527553', '/weibo/'), { view: 'posts', uid: '1401527553' })
  assert.deepEqual(parseAppRoute('/group/3', '/weibo/'), { view: 'group', groupId: '3' })
  assert.deepEqual(parseAppRoute('/weibo/user/1401527553/', '/weibo/'), { view: 'posts', uid: '1401527553' })
})

test('ignores the root path and invalid ids', () => {
  assert.equal(parseAppRoute('/weibo/', '/weibo/'), null)
  assert.equal(parseAppRoute('/weibo/group/abc', '/weibo/'), null)
  assert.equal(parseAppRoute('/weibo/group/0', '/weibo/'), null)
})

test('builds deep links under a base path with or without a trailing slash', () => {
  assert.equal(appRouteURL({ view: 'group', groupId: '4761715839862414' }, '/weibo/'), '/weibo/group/4761715839862414')
  assert.equal(appRouteURL({ view: 'posts', uid: '1401527553' }, '/weibo'), '/weibo/user/1401527553')
})
