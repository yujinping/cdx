import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const vendorDir = path.join(here, 'vendor/codemirror');
const simpleAddonPath = path.join(vendorDir, 'addon/mode/simple.js');
const modePath = (name) => path.join(vendorDir, 'mode', `${name}.js`);

function fakeCodeMirror() {
  const modes = new Map();
  const mimes = new Map();
  const CM = function (host, options) {
    const editor = {
      options: Object.assign({}, options),
      value: '',
      setOption(key, value) { this.options[key] = value; },
      setValue(value) { this.value = value; },
      clearHistory() {},
      scrollTo() {},
      refresh() {},
    };
    CM.editor = editor;
    CM.host = host;
    return editor;
  };
  CM.modes = modes;
  CM.mimes = mimes;
  CM.defineMode = (name, factory) => { modes.set(name, factory); };
  CM.defineMIME = (mime, name) => { mimes.set(mime, name); };
  CM.getMode = (config, mime) => {
    const name = mimes.get(mime);
    const factory = name ? modes.get(name) : null;
    return factory ? factory(config) : null;
  };
  CM.copyState = (mode, state) => (mode.copyState ? mode.copyState(state) : Object.assign({}, state));
  CM.startState = (mode) => (mode.startState ? mode.startState() : {});
  CM.Pass = 'CodeMirror.Pass';
  return CM;
}

class FakeStringStream {
  constructor(string) {
    this.string = string;
    this.pos = 0;
    this.start = 0;
  }
  eol() { return this.pos >= this.string.length; }
  sol() { return this.pos === 0; }
  next() {
    if (this.pos >= this.string.length) return undefined;
    return this.string.charAt(this.pos++);
  }
  backUp(n) { this.pos = Math.max(0, this.pos - n); }
  current() { return this.string.slice(this.start, this.pos); }
  indentation() {
    let i = 0;
    while (this.string.charAt(i) === ' ') i++;
    return i;
  }
  match(pattern) {
    const rest = this.string.slice(this.pos);
    if (typeof pattern === 'string') {
      if (!rest.startsWith(pattern)) return null;
      this.pos += pattern.length;
      return pattern;
    }
    const m = pattern.exec(rest);
    if (!m || m.index !== 0) return null;
    this.pos += m[0].length;
    return m;
  }
}

function tokenize(mode, text) {
  const state = mode.startState();
  const tokens = [];
  for (const line of text.split('\n')) {
    const stream = new FakeStringStream(line);
    while (!stream.eol()) {
      stream.start = stream.pos;
      const token = mode.token(stream, state);
      if (stream.pos === stream.start) stream.pos++;
      tokens.push([token, stream.current()]);
    }
  }
  return tokens;
}

function loadVendorModes(names) {
  const CM = fakeCodeMirror();
  const ctx = vm.createContext({ CodeMirror: CM });
  vm.runInContext(fs.readFileSync(simpleAddonPath, 'utf8'), ctx);
  for (const name of names) {
    vm.runInContext(fs.readFileSync(modePath(name), 'utf8'), ctx);
  }
  return CM;
}

function fakeBody() {
  return {
    textContent: '',
    children: [],
    appendChild(node) { this.children.push(node); },
  };
}

function installDom({ failScript = () => false } = {}) {
  const calls = [];
  const runtimeErrors = [];
  const CM = fakeCodeMirror();
  const windowObj = { CodeMirror: null };
  const scriptContext = vm.createContext({ CodeMirror: null });
  const document = {
    hidden: false,
    getElementById: () => null,
    head: {
      appendChild(el) {
        if (el.tagName !== 'SCRIPT') return;
        const url = new URL(el.src);
        calls.push(url.pathname);
        queueMicrotask(() => {
          if (failScript(url.pathname)) {
            el.onerror?.();
            return;
          }
          try {
            if (url.pathname.endsWith('/codemirror.js')) {
              windowObj.CodeMirror = CM;
            } else if (!url.pathname.endsWith('/runmode.js')) {
              scriptContext.CodeMirror = windowObj.CodeMirror;
              vm.runInContext(fs.readFileSync(fileURLToPath(url), 'utf8'), scriptContext);
            }
          } catch (err) {
            runtimeErrors.push(err);
          }
          el.onload?.();
        });
      },
    },
    createElement(tag) {
      return { tagName: tag.toUpperCase(), style: {}, setAttribute() {}, remove() {} };
    },
  };
  const prev = { document: globalThis.document, window: globalThis.window, raf: globalThis.requestAnimationFrame };
  globalThis.document = document;
  globalThis.window = windowObj;
  globalThis.requestAnimationFrame = (fn) => { fn(); return 0; };
  return {
    CM,
    calls,
    runtimeErrors,
    restore() {
      globalThis.document = prev.document;
      globalThis.window = prev.window;
      globalThis.requestAnimationFrame = prev.raf;
    },
  };
}

let moduleSeq = 0;
async function freshFilecm() {
  moduleSeq += 1;
  return import(`./filecm.js?simple-mode-test=${moduleSeq}`);
}

test('simple mode 依赖缺失时 rust / dockerfile 无法注册（失败复现）', () => {
  for (const name of ['rust', 'dockerfile']) {
    const CM = fakeCodeMirror();
    assert.throws(
      () => vm.runInNewContext(fs.readFileSync(modePath(name), 'utf8'), { CodeMirror: CM }),
      /defineSimpleMode is not a function/,
    );
    assert.equal(CM.modes.size, 0);
  }
});

test('vendored simple 插件让 rust / dockerfile mode 注册并产出 token', () => {
  const CM = loadVendorModes(['rust', 'dockerfile']);

  const rust = CM.getMode({ indentUnit: 2 }, 'text/x-rustsrc');
  assert.ok(rust, 'rust mode 应已注册');
  const rustTokens = tokenize(rust, 'fn main() { let x = "hi"; // c').map(([token]) => token);
  assert.ok(rustTokens.includes('keyword'));
  assert.ok(rustTokens.includes('def'));
  assert.ok(rustTokens.includes('string'));
  assert.ok(rustTokens.includes('comment'));

  const dockerfile = CM.getMode({ indentUnit: 2 }, 'text/x-dockerfile');
  assert.ok(dockerfile, 'dockerfile mode 应已注册');
  const dockerTokens = tokenize(dockerfile, '# note\nFROM rust:1.80 AS build\nRUN echo "hi"').map(([token]) => token);
  assert.ok(dockerTokens.includes('comment'));
  assert.ok(dockerTokens.includes('keyword'));
  assert.ok(dockerTokens.includes('string'));
});

test('showCodeView 为 rust 先加载 simple 插件再加载 mode', async () => {
  const dom = installDom();
  try {
    const { showCodeView } = await freshFilecm();
    const body = fakeBody();
    const editor = await showCodeView(body, 'fn main() {}', '/repo/src/main.rs');
    assert.ok(editor, 'rust 应命中 CodeMirror 而非回退');
    assert.equal(editor.options.mode, 'text/x-rustsrc');
    assert.equal(dom.CM.mimes.get('text/x-rustsrc'), 'rust');
    const addonIdx = dom.calls.findIndex((p) => p.endsWith('/addon/mode/simple.js'));
    const modeIdx = dom.calls.findIndex((p) => p.endsWith('/mode/rust.js'));
    assert.ok(addonIdx >= 0, '应加载 addon/mode/simple.js');
    assert.ok(modeIdx > addonIdx, '插件必须在 rust mode 之前加载');
    assert.equal(dom.runtimeErrors.length, 0);
  } finally {
    dom.restore();
  }
});

test('不需要插件的 mode 不加载 simple addon', async () => {
  const dom = installDom();
  try {
    const { showCodeView } = await freshFilecm();
    const editor = await showCodeView(fakeBody(), 'package main', '/repo/main.go');
    assert.ok(editor);
    assert.equal(dom.CM.mimes.get('text/x-go'), 'go');
    assert.ok(!dom.calls.some((p) => p.endsWith('/addon/mode/simple.js')));
  } finally {
    dom.restore();
  }
});

test('simple 插件加载失败后重试能重新加载', async () => {
  let failNext = true;
  const dom = installDom({
    failScript: (p) => {
      if (!failNext || !p.endsWith('/addon/mode/simple.js')) return false;
      failNext = false;
      return true;
    },
  });
  try {
    const { showCodeView } = await freshFilecm();
    const first = await showCodeView(fakeBody(), 'fn main() {}', '/repo/src/main.rs');
    assert.equal(first, null, '首次插件加载失败应回退纯文本');
    const second = await showCodeView(fakeBody(), 'fn main() {}', '/repo/src/main.rs');
    assert.ok(second, '重试应重新加载插件并成功');
    assert.equal(second.options.mode, 'text/x-rustsrc');
  } finally {
    dom.restore();
  }
});
