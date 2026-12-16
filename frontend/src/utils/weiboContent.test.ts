import assert from 'node:assert/strict'
import test from 'node:test'
import { weiboContentSegments } from './weiboContent.ts'

test('renders mentions, link card labels and line breaks like native Weibo', () => {
  const html = [
    '回复<a href=/n/邢立达 usercard="name=@邢立达">@邢立达</a>:新版假设读者是祖国的花朵。',
    '<a target="_blank" href="https://weibo.com/6827625527/P6bYk0WEM">',
    '<img class="icon-link" title="http://t.cn/A6uw25fn" src="https://h5.sinaimg.cn/icon.png"/>微博正文</a>',
    ' //<a href=/n/邢立达 usercard="name=@邢立达">@邢立达</a>:新的不如旧版吗?<br />结束'
  ].join('')
  assert.deepEqual(weiboContentSegments(html), [
    { type: 'text', text: '回复' },
    { type: 'mention', text: '@邢立达', href: 'https://weibo.com/n/邢立达' },
    { type: 'text', text: ':新版假设读者是祖国的花朵。' },
    { type: 'link', text: '微博正文', href: 'https://weibo.com/6827625527/P6bYk0WEM', icon: 'https://h5.sinaimg.cn/icon.png' },
    { type: 'text', text: ' //' },
    { type: 'mention', text: '@邢立达', href: 'https://weibo.com/n/邢立达' },
    { type: 'text', text: ':新的不如旧版吗?\n结束' }
  ])
})

test('topics and emoji images keep their native labels', () => {
  const html = '话题<a href="https://s.weibo.com/weibo?q=%23AI%23" target="_blank">#AI#</a><img alt="[允悲]" title="[允悲]" src="https://face.t.sinajs.cn/emoji.png">'
  assert.deepEqual(weiboContentSegments(html), [
    { type: 'text', text: '话题' },
    { type: 'link', text: '#AI#', href: 'https://s.weibo.com/weibo?q=%23AI%23' },
    { type: 'text', text: '[允悲]' }
  ])
})

test('falls back to plain text links when HTML is unavailable', () => {
  assert.deepEqual(weiboContentSegments('', '看 http://t.cn/abc'), [
    { type: 'text', text: '看 ' },
    { type: 'link', text: 'http://t.cn/abc', href: 'http://t.cn/abc' }
  ])
  assert.deepEqual(weiboContentSegments(undefined, ''), [])
})

test('truncated long posts use the full text instead of an expand control', () => {
  const html = '前面被截断的内容…<span class="expand">展开</span>'
  assert.deepEqual(weiboContentSegments(html, '前面完整内容 @某人 和 http://t.cn/abc'), [
    { type: 'text', text: '前面完整内容 ' },
    { type: 'mention', text: '@某人', href: 'https://weibo.com/n/某人' },
    { type: 'text', text: ' 和 ' },
    { type: 'link', text: 'http://t.cn/abc', href: 'http://t.cn/abc' }
  ])
})

test('long post links use the native label and icon from url metadata', () => {
  const html = '底层原理我以前讲过（<a href="https://weibo.com/1/P1"><img class="icon-link" src="https://h5.sinaimg.cn/1.png"/>微博正文</a>）。…<span class="expand">展开</span>'
  const urls = [
    { shortUrl: 'http://t.cn/A6rro2Q1', longUrl: 'https://weibo.com/1401527553/PnwChzVdW', title: '微博正文', icon: 'https://h5.sinaimg.cn/upload/2015/09/25/3/timeline_card_small_weibo.png' },
    { shortUrl: 'http://t.cn/A6rBk5L2', longUrl: 'https://weibo.com/1401527553/MyTXRaR01', title: '微博正文', icon: 'https://h5.sinaimg.cn/2.png' }
  ]
  assert.deepEqual(weiboContentSegments(html, '底层原理我以前讲过（http://t.cn/A6rro2Q1 http://t.cn/A6rBk5L2）。', urls), [
    { type: 'text', text: '底层原理我以前讲过（' },
    { type: 'link', text: '微博正文', href: 'https://weibo.com/1401527553/PnwChzVdW', icon: 'https://h5.sinaimg.cn/upload/2015/09/25/3/timeline_card_small_weibo_default.png' },
    { type: 'text', text: ' ' },
    { type: 'link', text: '微博正文', href: 'https://weibo.com/1401527553/MyTXRaR01', icon: 'https://h5.sinaimg.cn/2.png' },
    { type: 'text', text: '）。' }
  ])
})
