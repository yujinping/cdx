// 手机 PWA 冷启动顶栏发糊：顶栏的 backdrop-filter 没有可模糊的对象，
// WebKit 在启动遮罩淡出后会留下一层未被重新合成的模糊快照。
// 这里把「顶栏不许有 blur」「遮罩摘干净」「首屏不抢焦点」三件事钉死。
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const read = (name) => readFile(new URL('./' + name, import.meta.url), 'utf8');

const fnBody = (src, name) => {
  const m = src.match(new RegExp(`function ${name}\\([^)]*\\)[^{]*\\{([\\s\\S]*?)\\n\\}`));
  assert.ok(m, `缺少 ${name}()`);
  return m[1];
};

test('顶栏没有 backdrop-filter：它背后永远没有内容滚过，blur 只会在 WebKit 上留残影', async () => {
  const css = await read('style.css');
  const topbar = [...css.matchAll(/#topbar \{([^}]*)\}/g)].map((m) => m[1])
    .find((body) => /background: var\(--topbar-bg\)/.test(body));
  assert.ok(topbar, '缺少 #topbar 主规则');
  assert.doesNotMatch(topbar, /backdrop-filter/);
});

test('两处顶栏补块也不带 backdrop-filter（桌面右栏 / 手机横屏右栏）', async () => {
  const css = await read('style.css');
  const fillers = [...css.matchAll(/([^{}]*fp-open:not\(\.fp-full\)::after) \{([^}]*)\}/g)];
  assert.equal(fillers.length, 2, '顶栏补块应恰好两处');
  for (const [, sel, body] of fillers) {
    assert.doesNotMatch(body, /backdrop-filter/, `${sel.trim()} 不该有 backdrop-filter`);
  }
});

test('只删滤镜：顶栏底色变量与抽屉遮罩的 blur 都保留', async () => {
  const css = await read('style.css');
  assert.match(css, /--topbar-bg: var\(--bg\);/);
  assert.doesNotMatch(css, /:root\[data-theme="light"\][^}]*--topbar-bg:/, '亮色不再单独覆盖顶栏底色，须与 --bg 一致');
  const topbar = [...css.matchAll(/#topbar \{([^}]*)\}/g)].map((m) => m[1])
    .find((body) => /background: var\(--topbar-bg\)/.test(body));
  assert.match(topbar, /background: var\(--topbar-bg\)/);
  const backdrop = css.match(/#backdrop \{([^}]*)\}/)[1];
  assert.match(backdrop, /backdrop-filter: blur\(2px\)/);
});

test('启动遮罩的淡出仍然保留，只是收尾方式变了', async () => {
  const css = await read('style.css');
  const boot = css.match(/\.boot \{([^}]*)\}/)[1];
  assert.match(boot, /transition: opacity 0\.35s ease;/);
  assert.match(css, /\.boot\.done \{ opacity: 0; pointer-events: none; \}/);
});

test('hideBoot() 淡出后把遮罩整块移出 DOM，强制下层重新合成', async () => {
  const js = await read('app.js');
  const body = fnBody(js, 'hideBoot');
  assert.match(body, /el\.remove\(\)/);
  assert.match(body, /setTimeout\(/, '仍要等淡出结束再摘');
});

test('首屏不抢焦点：newThread 支持 focus 开关，boot 冷启动传 false', async () => {
  const js = await read('app.js');
  assert.match(js, /function newThread\(clearStorage = true, \{ focus = true \} = \{\}\)/);
  const body = fnBody(js, 'newThread');
  assert.match(body, /if \(focus\) \$\('#input'\)\?\.focus\(\);/);
  assert.doesNotMatch(body, /\n  \$\('#input'\)\?\.focus\(\);/, '不应再有无条件聚焦');
  assert.match(js, /if \(!state\.threadId\) newThread\(false, \{ focus: false \}\);/);
  // 用户主动新建（按钮 / 快捷键 / 归档后）保持默认聚焦
  assert.match(js, /newThread\(\);/);
});

test('状态栏让位：App 整体让开 iOS 顶部安全区，玻璃下面只剩纯色', async () => {
  const css = await read('style.css');
  const app = css.match(/^#app \{([^}]*)\}/m);
  assert.ok(app, '缺少 #app 主规则');
  assert.match(app[1], /padding-top: env\(safe-area-inset-top\);/,
    '没有顶部安全区，顶栏首行会画到 iOS 状态栏（Liquid Glass）底下');
  assert.doesNotMatch(app[1], /padding-bottom: env\(safe-area-inset-top\)/);
});

test('固定定位的左栏让开顶部安全区并对齐顶栏第一行中心', async () => {
  const css = await read('style.css');
  const padded = [...css.matchAll(/([^{}]*#sidebar) \{([^}]*)\}/g)]
    .filter(([, , body]) => /padding-top: calc\(var\(--topbar-row1-center\) - 15px\);/.test(body));
  assert.ok(padded.length >= 2, `竖屏抽屉与横屏抽屉都要补，实际只有 ${padded.length} 处`);
  assert.match(css, /@media \(max-width: 820px\) \{[\s\S]*?:root \{ --topbar-row1-center: calc\(25px \+ env\(safe-area-inset-top\)\); \}/,
    '固定抽屉的默认行中心要包含顶部安全区');
});

test('全屏右栏是 fixed，同样补顶部安全区', async () => {
  const css = await read('style.css');
  const block = css.match(/body\.fp-full\.fp-open \.filepanel \{([^}]*)\}/);
  assert.ok(block, '缺少 fp-full 的 .filepanel 规则');
  assert.match(block[1], /padding-top: env\(safe-area-inset-top\);/);
});

test('只加顶部：底部安全区三处仍原样保留', async () => {
  const css = await read('style.css');
  assert.equal((css.match(/env\(safe-area-inset-bottom\)/g) || []).length, 3,
    '底部（输入区 / 贴底）的安全区不该被这次改动影响');
});

// ---------------------------------------------------------------- 第三轮：iOS 26/27 安装态顶边渐进模糊
// 这层糊是 iOS 给安装态 PWA 自绘的（Safari 标签页正常），网页侧没有开关；
// 唯一已验证的绕法是在页面顶端放一条真实、贴顶、够高、实色的 fixed 元素，让顶边采样到纯色。

// 约定：该 @media 块追加在 style.css 末尾，切到文件尾即块体。
const standaloneBlock = (css) => {
  const i = css.indexOf('@media (display-mode: standalone)');
  assert.ok(i >= 0, '缺少 @media (display-mode: standalone) 块');
  return css.slice(i);
};

test('压边条是真实元素且排在 #app 之前（伪元素不套用 iOS 的实色顶边判定）', async () => {
  const html = await read('index.html');
  assert.match(html, /<div id="top-strip" aria-hidden="true"><\/div>/);
  assert.ok(html.indexOf('id="top-strip"') < html.indexOf('id="app"'), '压边条要在 #app 之前');
  const css = await read('style.css');
  assert.doesNotMatch(css, /#top-strip::?(before|after)/, '伪元素无效，必须真实节点');
});

test('压边条默认不渲染：桌面 / Safari 标签页 / Android 零变化', async () => {
  const css = await read('style.css');
  const base = css.match(/(?:^|\n)#top-strip \{([^}]*)\}/);
  assert.ok(base, '缺少 #top-strip 基线规则');
  assert.match(base[1], /display: none;/);
});

test('安装态压边条：贴顶、够高、实色、不吃点击、低于启动遮罩', async () => {
  const css = standaloneBlock(await read('style.css'));
  const m = css.match(/#top-strip \{([^}]*)\}/);
  assert.ok(m, 'standalone 里缺少 #top-strip 规则');
  const body = m[1];
  assert.match(body, /position: fixed;/);
  assert.match(body, /top: 0;/);
  const h = body.match(/height: calc\(env\(safe-area-inset-top\) \+ (\d+)px\);/);
  assert.ok(h, '高度应基于顶部安全区再加一段实心带');
  assert.ok(Number(h[1]) >= 6, `实心带至少 6px 才压得住，实际 ${h[1]}px`);
  assert.match(body, /background: var\(--bg\);/);
  assert.doesNotMatch(body, /backdrop-filter|gradient|rgba\(/, '必须实色，模糊 / 渐变 / 半透明都不行');
  assert.match(body, /pointer-events: none;/);
  const z = body.match(/z-index: (\d+);/);
  assert.ok(z && Number(z[1]) < 200, '压边条不能盖住启动遮罩（z-index 200）');
});

test('安装态内容再让 12px，非安装态仍是裸安全区', async () => {
  const css = await read('style.css');
  const app = standaloneBlock(css).match(/#app \{([^}]*)\}/);
  assert.ok(app, 'standalone 里缺少 #app 覆盖');
  assert.match(app[1], /padding-top: calc\(env\(safe-area-inset-top\) \+ 12px\);/);
  const base = css.match(/^#app \{([^}]*)\}/m)[1];
  assert.match(base, /padding-top: env\(safe-area-inset-top\);/);
  assert.doesNotMatch(base, /\+ 12px/, '基线规则必须保持零变化');
});

test('安装态全屏右栏同样让 12px，否则首行被压边条盖住', async () => {
  const block = standaloneBlock(await read('style.css'));
  const m = block.match(/body\.fp-full\.fp-open \.filepanel \{([^}]*)\}/);
  assert.ok(m, 'standalone 里缺少 fp-full 覆盖');
  assert.match(m[1], /padding-top: calc\(env\(safe-area-inset-top\) \+ 12px\);/);
});
