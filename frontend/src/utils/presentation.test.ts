import assert from 'node:assert/strict'
import test from 'node:test'
import { linkSegments } from './presentation.ts'

test('plain text is returned as a single segment', () => {
  assert.deepEqual(linkSegments('今天没有链接'), [{ text: '今天没有链接' }])
})

test('URLs embedded in text become link segments without losing text', () => {
  assert.deepEqual(linkSegments('回复@某人:http://t.cn/AXVhzzcJ //@某人:图片'), [
    { text: '回复@某人:' },
    { text: 'http://t.cn/AXVhzzcJ', url: 'http://t.cn/AXVhzzcJ' },
    { text: ' //@某人:图片' }
  ])
})

test('trailing punctuation is kept outside the URL', () => {
  assert.deepEqual(linkSegments('看这里 https://weibo.com/u/1。还有 https://t.cn/abc).'), [
    { text: '看这里 ' },
    { text: 'https://weibo.com/u/1', url: 'https://weibo.com/u/1' },
    { text: '。还有 ' },
    { text: 'https://t.cn/abc', url: 'https://t.cn/abc' },
    { text: ').' }
  ])
})

test('empty content yields no segments', () => {
  assert.deepEqual(linkSegments(''), [])
  assert.deepEqual(linkSegments(undefined), [])
})
