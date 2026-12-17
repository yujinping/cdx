import test from 'node:test';
import assert from 'node:assert/strict';
import { existsSync, readFileSync } from 'node:fs';

const modePath = (name) => new URL(`./vendor/codemirror/mode/${name}.js`, import.meta.url);

class TokenStream {
  constructor(string) {
    this.string = string;
    this.pos = 0;
    this.start = 0;
  }
  eol() { return this.pos >= this.string.length; }
  peek() { return this.string.charAt(this.pos); }
  next() {
    if (this.pos >= this.string.length) return undefined;
    return this.string.charAt(this.pos++);
  }
  sol() { return this.pos === 0; }
  current() { return this.string.slice(this.start, this.pos); }
  column() { return this.pos; }
  indentation() { return /^\s*/.exec(this.string.slice(0, this.pos))[0].length; }
  skipToEnd() { this.pos = this.string.length; }
  eat(match) {
    const ch = this.peek();
    const hit = typeof match === 'string' ? ch === match : match.test(ch);
    if (hit) this.pos++;
    return hit ? ch : undefined;
  }
  eatWhile(match) {
    const from = this.pos;
    while (!this.eol() && match.test(this.peek())) this.pos++;
    return this.pos > from;
  }
  eatSpace() {
    const from = this.pos;
    while (!this.eol() && /\s/.test(this.peek())) this.pos++;
    return this.pos > from;
  }
  backUp(n) { this.pos = Math.max(this.start, this.pos - n); }
  match(pattern, consume = true, caseInsensitive = false) {
    let source = this.string.slice(this.pos);
    if (caseInsensitive) source = source.toLowerCase();
    const found = pattern instanceof RegExp
      ? source.match(new RegExp(pattern.source, pattern.flags.replace('g', '')))
      : source.startsWith(caseInsensitive ? pattern.toLowerCase() : pattern)
        ? [pattern]
        : null;
    if (!found || (found.index ?? 0) > 0) return null;
    if (consume !== false) this.pos += found[0].length;
    return found;
  }
}

function loadMode(name) {
  const file = modePath(name);
  assert.ok(existsSync(file), `缺少本地 CodeMirror mode: ${name}`);
  const definitions = new Map();
  const mimes = new Map();
  const CodeMirror = {
    defineMode(modeName, factory) { definitions.set(modeName, factory); },
    defineMIME(mime, modeName) { mimes.set(mime, modeName); },
  };
  new Function('CodeMirror', readFileSync(file, 'utf8'))(CodeMirror);
  assert.ok(definitions.has(name), `mode ${name} 没有注册`);
  return { mode: definitions.get(name)({ indentUnit: 2 }), mimes };
}

function stylesFor(mode, lines) {
  const state = mode.startState();
  const styles = new Set();
  for (const line of lines) {
    const stream = new TokenStream(line);
    while (!stream.eol()) {
      stream.start = stream.pos;
      const before = stream.pos;
      const style = mode.token(stream, state);
      if (style) styles.add(style);
      if (stream.pos === before) stream.next();
    }
  }
  return styles;
}

test('Groovy mode 是本地资源并高亮注释、关键字和字符串', () => {
  const { mode, mimes } = loadMode('groovy');
  assert.equal(mimes.get('text/x-groovy'), 'groovy');
  const styles = stylesFor(mode, ['// 注释', "def plugin = 'java'"]);
  assert.ok(styles.has('comment'));
  assert.ok(styles.has('keyword'));
  assert.ok([...styles].some((style) => style.startsWith('string')));
});

test('ProGuard mode 高亮注释、规则名、修饰符和通配符模式', () => {
  const { mode, mimes } = loadMode('proguard');
  assert.equal(mimes.get('text/x-proguard'), 'proguard');
  const styles = stylesFor(mode, [
    '# 保留入口',
    '-keep public class com.example.Main {',
    '    *;',
    '}',
    '-dontwarn com.example.**',
  ]);
  assert.ok(styles.has('comment'));
  assert.ok(styles.has('keyword'));
  assert.ok(styles.has('punctuation'));
  assert.ok(styles.has('variable-3'));
});
