/* 右栏源码预览的只读高亮：按需加载本地 vendored CodeMirror 5。
 *
 * 资源放在 ./vendor/codemirror 下，随二进制内嵌分发；CSP 的 script-src
 * 是 'self'，不能用 CDN。语言 mode 各是一个小文件，只有真正打开该语言的
 * 源码时才加载，首次打开代码文件只需多拉 code mirror 本体一个文件。
 */

const BASE = new URL('./vendor/codemirror/', import.meta.url);

/* 各 mode 之间的依赖：htmlmixed 需要 xml/javascript/css，php 需要前三个，
   jsx/markdown 需要 javascript/xml。加载时先满足依赖。 */
const MODE_DEPS = {
  htmlmixed: ['xml', 'javascript', 'css'],
  jsx: ['javascript'],
  markdown: ['xml'],
  php: ['xml', 'clike', 'htmlmixed'],
};

/* 某些 mode 依赖 CodeMirror addon，例如 rust / dockerfile 用 defineSimpleMode。
   插件必须先于 mode 文件执行，否则 mode 注册时会直接抛错。 */
const MODE_ADDONS = {
  rust: ['simple'],
  dockerfile: ['simple'],
};

/* 语言 → 用到哪个 mode 文件、以什么 MIME 交给 CodeMirror。 */
const SPECS = {
  javascript: { mode: 'javascript', mime: 'text/javascript' },
  typescript: { mode: 'javascript', mime: 'text/typescript' },
  json: { mode: 'javascript', mime: 'application/json' },
  jsx: { mode: 'jsx', mime: 'text/jsx' },
  tsx: { mode: 'jsx', mime: 'text/typescript-jsx' },
  css: { mode: 'css', mime: 'text/css' },
  html: { mode: 'htmlmixed', mime: 'text/html' },
  xml: { mode: 'xml', mime: 'text/xml' },
  markdown: { mode: 'markdown', mime: 'text/x-markdown' },
  go: { mode: 'go', mime: 'text/x-go' },
  python: { mode: 'python', mime: 'text/x-python' },
  rust: { mode: 'rust', mime: 'text/x-rustsrc' },
  swift: { mode: 'swift', mime: 'text/x-swift' },
  kotlin: { mode: 'clike', mime: 'text/x-kotlin' },
  java: { mode: 'clike', mime: 'text/x-java' },
  c: { mode: 'clike', mime: 'text/x-csrc' },
  cpp: { mode: 'clike', mime: 'text/x-c++src' },
  csharp: { mode: 'clike', mime: 'text/x-csharp' },
  objc: { mode: 'clike', mime: 'text/x-objectivec' },
  scala: { mode: 'clike', mime: 'text/x-scala' },
  shell: { mode: 'shell', mime: 'text/x-sh' },
  powershell: { mode: 'powershell', mime: 'application/x-powershell' },
  yaml: { mode: 'yaml', mime: 'text/x-yaml' },
  toml: { mode: 'toml', mime: 'text/x-toml' },
  sql: { mode: 'sql', mime: 'text/x-sql' },
  ruby: { mode: 'ruby', mime: 'text/x-ruby' },
  groovy: { mode: 'groovy', mime: 'text/x-groovy' },
  proguard: { mode: 'proguard', mime: 'text/x-proguard' },
  php: { mode: 'php', mime: 'application/x-httpd-php' },
  lua: { mode: 'lua', mime: 'text/x-lua' },
  perl: { mode: 'perl', mime: 'text/x-perl' },
  dockerfile: { mode: 'dockerfile', mime: 'text/x-dockerfile' },
  properties: { mode: 'properties', mime: 'text/x-properties' },
  diff: { mode: 'diff', mime: 'text/x-diff' },
  nginx: { mode: 'nginx', mime: 'text/x-nginx-conf' },
  cmake: { mode: 'cmake', mime: 'text/x-cmake' },
  protobuf: { mode: 'protobuf', mime: 'text/x-protobuf' },
};

const EXT_SPECS = {
  js: 'javascript', mjs: 'javascript', cjs: 'javascript', jsx: 'jsx',
  ts: 'typescript', mts: 'typescript', cts: 'typescript', tsx: 'tsx',
  json: 'json', jsonc: 'json', json5: 'json',
  css: 'css', scss: 'css', less: 'css', sass: 'css',
  html: 'html', htm: 'html', vue: 'html', svelte: 'html', astro: 'html',
  xml: 'xml', xsl: 'xml', xslt: 'xml', svg: 'xml', plist: 'xml', rss: 'xml',
  md: 'markdown', markdown: 'markdown', mdx: 'markdown',
  go: 'go',
  py: 'python', pyi: 'python', pyw: 'python',
  rs: 'rust', swift: 'swift',
  kt: 'kotlin', kts: 'kotlin',
  java: 'java',
  c: 'c', h: 'c',
  cc: 'cpp', cpp: 'cpp', cxx: 'cpp', hpp: 'cpp', hh: 'cpp', hxx: 'cpp',
  cs: 'csharp', m: 'objc', mm: 'objc', scala: 'scala',
  sh: 'shell', bash: 'shell', zsh: 'shell', ksh: 'shell', fish: 'shell',
  ps1: 'powershell', psm1: 'powershell',
  yml: 'yaml', yaml: 'yaml', toml: 'toml', sql: 'sql',
  rb: 'ruby', gemspec: 'ruby', rake: 'ruby',
  php: 'php', lua: 'lua', pl: 'perl', pm: 'perl',
  diff: 'diff', patch: 'diff', proto: 'protobuf', cmake: 'cmake',
  ini: 'properties', cfg: 'properties', conf: 'properties', env: 'properties',
  properties: 'properties', editorconfig: 'properties', nginx: 'nginx',
  gradle: 'groovy', aidl: 'java', pro: 'proguard',
};

const NAME_SPECS = {
  dockerfile: 'dockerfile',
  makefile: 'shell',
  'go.mod': 'toml',
  'go.sum': 'toml',
  cmakelists: 'cmake',
  'cmakelists.txt': 'cmake',
  gemfile: 'ruby',
  rakefile: 'ruby',
  nginx: 'nginx',
  gradlew: 'shell',
  '.gitignore': 'properties',
  '.gitattributes': 'properties',
  '.gitmodules': 'properties',
  '.npmrc': 'properties',
  '.env': 'properties',
};

function baseName(p) {
  const s = String(p || '');
  return s.slice(s.lastIndexOf('/') + 1);
}

export function codeSpecFor(path) {
  const base = baseName(path).toLowerCase();
  if (base.startsWith('dockerfile')) return SPECS.dockerfile;
  const byName = NAME_SPECS[base];
  if (byName) return SPECS[byName];
  const dot = base.lastIndexOf('.');
  if (dot < 0) return null;
  const spec = EXT_SPECS[base.slice(dot + 1)];
  return spec ? SPECS[spec] : null;
}

/* Markdown 代码围栏里的语言名 → 上面的 SPECS key。 */
const LANG_ALIASES = {
  js: 'javascript', javascript: 'javascript', node: 'javascript', mjs: 'javascript',
  ts: 'typescript', typescript: 'typescript', tsx: 'tsx', jsx: 'jsx',
  json: 'json', jsonc: 'json',
  html: 'html', htm: 'html', vue: 'html', svelte: 'html',
  xml: 'xml', svg: 'xml', css: 'css', scss: 'css', less: 'css',
  md: 'markdown', markdown: 'markdown', gfm: 'markdown',
  go: 'go', golang: 'go',
  py: 'python', python: 'python',
  rs: 'rust', rust: 'rust',
  java: 'java', kt: 'kotlin', kotlin: 'kotlin',
  c: 'c', h: 'c', cpp: 'cpp', 'c++': 'cpp', cxx: 'cpp', cc: 'cpp',
  cs: 'csharp', csharp: 'csharp', 'c#': 'csharp', objc: 'objc',
  swift: 'swift', scala: 'scala',
  sh: 'shell', bash: 'shell', zsh: 'shell', shell: 'shell', console: 'shell', fish: 'shell',
  ps1: 'powershell', powershell: 'powershell',
  yml: 'yaml', yaml: 'yaml', toml: 'toml', ini: 'properties',
  sql: 'sql', rb: 'ruby', ruby: 'ruby', php: 'php', lua: 'lua',
  pl: 'perl', perl: 'perl',
  diff: 'diff', patch: 'diff', proto: 'protobuf', protobuf: 'protobuf',
  dockerfile: 'dockerfile', docker: 'dockerfile', makefile: 'shell',
  cmake: 'cmake', nginx: 'nginx',
};

let corePromise = null;
let runModePromise = null;
const modePromises = new Map();
const addonPromises = new Map();

function loadScript(src) {
  return new Promise((resolve, reject) => {
    const el = document.createElement('script');
    el.src = src;
    el.onload = () => resolve();
    el.onerror = () => { el.remove(); reject(new Error('加载编辑器资源失败')); };
    document.head.appendChild(el);
  });
}

function loadCore() {
  if (corePromise) return corePromise;
  corePromise = (async () => {
    if (!document.getElementById('cm-cdx-css')) {
      const link = document.createElement('link');
      link.id = 'cm-cdx-css';
      link.rel = 'stylesheet';
      link.href = new URL('codemirror.css', BASE).href;
      document.head.appendChild(link);
    }
    await loadScript(new URL('codemirror.js', BASE).href);
    if (!window.CodeMirror) throw new Error('编辑器初始化失败');
    return window.CodeMirror;
  })().catch((err) => { corePromise = null; throw err; });
  return corePromise;
}

function loadMode(name) {
  if (modePromises.has(name)) return modePromises.get(name);
  const work = (async () => {
    for (const dep of MODE_DEPS[name] || []) await loadMode(dep);
    for (const addon of MODE_ADDONS[name] || []) await loadAddon(addon);
    await loadScript(new URL(`mode/${name}.js`, BASE).href);
  })().catch((err) => { modePromises.delete(name); throw err; });
  modePromises.set(name, work);
  return work;
}

function loadAddon(name) {
  if (addonPromises.has(name)) return addonPromises.get(name);
  const work = (async () => {
    await loadScript(new URL(`addon/mode/${name}.js`, BASE).href);
  })().catch((err) => { addonPromises.delete(name); throw err; });
  addonPromises.set(name, work);
  return work;
}

/* Markdown 渲染出来的代码块：用 CodeMirror.runMode 生成 <span class="cm-*">，
   不创建编辑器实例，也就没有额外的光标、事件与内存开销。
   历史重建会一次插入很多消息，所以只处理进入视口的块，并按帧逐个让出主线程。 */
let highlightObserver = null;
const highlightWaiting = new Set();
let highlightQueue = Promise.resolve();

function highlightSpecFor(pre) {
  return SPECS[LANG_ALIASES[String(pre.dataset.hlLang || '').toLowerCase()]];
}

async function highlightBlock(pre) {
  const spec = highlightSpecFor(pre);
  if (!spec) return;
  let CM;
  try {
    CM = await loadCore();
    if (!runModePromise) runModePromise = loadScript(new URL('runmode.js', BASE).href);
    await runModePromise;
    await loadMode(spec.mode);
  } catch {
    runModePromise = null;
    return;
  }
  const code = pre.firstElementChild;
  if (!code || code.dataset.hl || !pre.isConnected) return;
  const text = code.textContent;
  code.dataset.hl = '1';
  code.classList.add('cm-s-cdx');
  try {
    CM.runMode(text, spec.mime, code);
  } catch {
    code.textContent = text;
  }
}

function enqueueHighlight(pre) {
  highlightQueue = highlightQueue.then(() => new Promise((resolve) => {
    if (typeof requestAnimationFrame === 'function' && !document.hidden) requestAnimationFrame(resolve);
    else setTimeout(resolve, 0);
  })).then(() => highlightBlock(pre)).catch(() => {});
}

export async function highlightRenderedCode(root) {
  if (!root || typeof document === 'undefined') return;
  const blocks = [...root.querySelectorAll('pre.code[data-hl-lang]')].filter((pre) => {
    const code = pre.firstElementChild;
    if (!code || code.dataset.hl) return false;
    if (!highlightSpecFor(pre)) return false;
    const text = code.textContent;
    return text.length <= 20000 && text.split('\n').length <= 2000;
  });
  if (!blocks.length) return;

  if (typeof IntersectionObserver !== 'function') {
    for (const pre of blocks) enqueueHighlight(pre);
    return;
  }
  if (!highlightObserver) {
    highlightObserver = new IntersectionObserver((entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        const pre = entry.target;
        highlightObserver.unobserve(pre);
        if (!highlightWaiting.has(pre)) continue;
        highlightWaiting.delete(pre);
        enqueueHighlight(pre);
      }
    }, { rootMargin: '240px 0px' });
  }
  // 重建会移除旧节点；下一轮观察前取消它们，避免观察列表一直攒着已脱离文档的块。
  for (const pre of highlightWaiting) {
    if (pre.isConnected) continue;
    highlightWaiting.delete(pre);
    highlightObserver.unobserve(pre);
  }
  for (const pre of blocks) {
    if (highlightWaiting.has(pre)) continue;
    highlightWaiting.add(pre);
    highlightObserver.observe(pre);
  }
}

/* 复用一个实例：右栏预览是一个共享的 body 节点，切 Tab 只换了内容，
   反复 new CodeMirror 会让旧实例连同窗口 resize 监听一起留在内存里。 */
let host = null;
let editor = null;

export function currentCodeEditor() {
  return editor;
}

export async function showCodeView(body, text, path, valid = () => true) {
  const spec = codeSpecFor(path);
  let CM;
  try {
    CM = await loadCore();
    if (!valid()) return null;
    if (spec) await loadMode(spec.mode);
  } catch {
    return null; // 资源加载失败时交给调用方退回纯文本
  }
  if (!valid()) return null;

  if (!host) {
    host = document.createElement('div');
    host.className = 'cm-host';
  }
  if (!editor) {
    body.textContent = '';
    body.appendChild(host);
    editor = CM(host, {
      value: '',
      mode: null,
      theme: 'cdx',
      readOnly: true,
      lineNumbers: true,
      lineWrapping: false,
      indentUnit: 2,
      tabSize: 4,
      scrollbarStyle: 'native',
      viewportMargin: 20,
      cursorBlinkRate: 0,
      // 只读视图不该吞掉 Tab，否则键盘用户会被困在编辑器里。
      extraKeys: { Tab: false, 'Shift-Tab': false },
      screenReaderLabel: '源码预览（只读）',
    });
  } else if (host.parentNode !== body) {
    body.textContent = '';
    body.appendChild(host);
  }

  const ed = editor;
  ed.setOption('mode', spec ? spec.mime : null);
  ed.setValue(text);
  ed.clearHistory();
  ed.scrollTo(0, 0);
  requestAnimationFrame(() => { if (valid()) ed.refresh(); });
  return ed;
}
