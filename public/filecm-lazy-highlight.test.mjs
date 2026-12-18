import test from 'node:test';
import assert from 'node:assert/strict';

import { highlightRenderedCode } from './filecm.js';

function fakePre(lang, code) {
  const codeEl = { dataset: {}, textContent: code, classList: { add() {} } };
  return {
    dataset: { hlLang: lang },
    firstElementChild: codeEl,
    isConnected: true,
  };
}

test('代码高亮只观察进入视口的块，不在渲染时同步跑完全部代码块', async () => {
  const pre1 = fakePre('go', 'package main\nfunc main() {}');
  const pre2 = fakePre('go', 'package other');

  const frames = [];
  const observed = [];
  let observerCallback = null;
  let observerOptions = null;
  let disconnectCount = 0;

  const prevDocument = globalThis.document;
  const prevIO = globalThis.IntersectionObserver;
  const prevRAF = globalThis.requestAnimationFrame;
  const prevWindow = globalThis.window;
  const prevSetTimeout = globalThis.setTimeout;

  globalThis.window = { CodeMirror: { runMode() {} } };
  globalThis.document = {
    hidden: false,
    createElement(tag) {
      return {
        tagName: String(tag).toUpperCase(),
        remove() {},
      };
    },
    getElementById() { return null; },
    head: {
      appendChild(el) {
        if (el.tagName === 'SCRIPT') queueMicrotask(() => el.onload?.());
      },
    },
  };
  globalThis.IntersectionObserver = class {
    constructor(cb, options) {
      observerCallback = cb;
      observerOptions = options;
    }
    observe(target) { observed.push(target); }
    unobserve() {}
    disconnect() { disconnectCount++; }
  };
  globalThis.requestAnimationFrame = (fn) => { frames.push(fn); return frames.length; };

  try {
    await highlightRenderedCode({ querySelectorAll: () => [pre1, pre2] });

    assert.deepEqual(observerOptions, { rootMargin: '240px 0px' });
    assert.equal(observed.length, 2);
    assert.equal(pre1.firstElementChild.dataset.hl, undefined);
    assert.equal(pre2.firstElementChild.dataset.hl, undefined);
    assert.equal(frames.length, 0, '进入视口前不应排高亮任务');

    // 只有进入视口的块才排队，且按帧执行（不一次性同步）。
    observerCallback([
      { isIntersecting: true, target: pre1 },
      { isIntersecting: false, target: pre2 },
    ]);
    await Promise.resolve();
    await Promise.resolve();
    assert.equal(frames.length, 1);
    assert.equal(pre1.firstElementChild.dataset.hl, undefined, '排队后也要等下一帧才执行');

    frames.shift()();
    await new Promise((resolve) => prevSetTimeout(resolve, 20));
    assert.equal(pre1.firstElementChild.dataset.hl, '1');
    assert.equal(pre2.firstElementChild.dataset.hl, undefined, '视口外的块不处理');
  } finally {
    globalThis.document = prevDocument;
    globalThis.IntersectionObserver = prevIO;
    globalThis.requestAnimationFrame = prevRAF;
    globalThis.window = prevWindow;
    assert.equal(disconnectCount, 0);
  }
});

test('环境不支持 IntersectionObserver 时退回按帧排队高亮', async () => {
  const pre = fakePre('json', '{"a":1}');
  const frames = [];
  const prevDocument = globalThis.document;
  const prevIO = globalThis.IntersectionObserver;
  const prevRAF = globalThis.requestAnimationFrame;

  globalThis.document = { hidden: false };
  globalThis.IntersectionObserver = undefined;
  globalThis.requestAnimationFrame = (fn) => { frames.push(fn); return frames.length; };

  try {
    await highlightRenderedCode({ querySelectorAll: () => [pre] });
    await new Promise((resolve) => setTimeout(resolve, 0));
    assert.equal(frames.length, 1);
    assert.equal(pre.firstElementChild.dataset.hl, undefined);
  } finally {
    globalThis.document = prevDocument;
    globalThis.IntersectionObserver = prevIO;
    globalThis.requestAnimationFrame = prevRAF;
  }
});
