import assert from 'node:assert/strict';
import { readFile, stat } from 'node:fs/promises';
import { existsSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';

const docsDir = dirname(fileURLToPath(import.meta.url));
const root = resolve(docsDir, '..');
const readmePath = join(root, 'README.md');

function imageRefs(text) {
  const out = [];
  for (const m of text.matchAll(/!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/g)) {
    out.push({ alt: m[1], src: m[2], html: false });
  }
  for (const m of text.matchAll(/<img\b[^>]*\bsrc="([^"]+)"[^>]*>/gi)) {
    const tag = m[0];
    const alt = tag.match(/\balt="([^"]*)"/i)?.[1] || '';
    out.push({ alt, src: m[1], html: true });
  }
  return out;
}

function relativeLinks(text) {
  const out = new Set();
  for (const m of text.matchAll(/\]\(([^)\s]+)(?:\s+"[^"]*")?\)/g)) {
    const href = m[1];
    if (/^(?:https?:|mailto:|#)/.test(href)) continue;
    out.add(href.split('#')[0]);
  }
  return [...out].filter(Boolean);
}

test('README is a visual landing page with real screenshot assets', async () => {
  const text = await readFile(readmePath, 'utf8');
  const lines = text.split('\n');

  assert.match(text, /^#\s+Codex Web\b/m, 'README should start with the Codex Web title');
  assert.match(text, /把 Codex CLI 装进浏览器/, 'README should keep the one-line positioning');
  assert.match(text, /curl -fsSL https:\/\/raw\.githubusercontent\.com\/yujinping\/cdx\/master\/install\.sh \| bash/, 'install command must remain');
  assert.match(text, /cdx start/, 'README must show cdx start');
  assert.ok(lines.length <= 180, `README should be <= 180 lines, got ${lines.length}`);

  const images = imageRefs(text);
  assert.ok(images.length >= 5, `README should embed at least 5 images, got ${images.length}`);
  const screenshots = images.filter((i) => /docs\/assets\/readme\/.*\.(?:webp|png)$/i.test(i.src));
  assert.ok(screenshots.length >= 5, `expected >=5 screenshots, got ${screenshots.length}`);

  for (const img of images) {
    assert.ok(img.alt.trim(), `image ${img.src} needs non-empty alt text`);
    if (/^(?:https?:|data:)/i.test(img.src)) continue;
    const file = join(root, img.src);
    assert.ok(existsSync(file), `image missing: ${img.src}`);
    const info = await stat(file);
    assert.ok(info.size <= 500 * 1024, `${img.src} should be <= 500KB, got ${info.size}`);
  }

  for (const doc of ['docs/usage.md', 'docs/operations.md', 'docs/security.md', 'docs/development.md', 'docs/assets/readme/SOURCES.md']) {
    assert.ok(existsSync(join(root, doc)), `missing split document: ${doc}`);
    assert.ok(text.includes(doc), `README should link to ${doc}`);
  }

  for (const href of relativeLinks(text)) {
    assert.ok(existsSync(join(root, href)), `broken relative link: ${href}`);
  }
});

test('README screenshots contain no private demo fingerprints', async () => {
  const readme = await readFile(readmePath, 'utf8');
  const sources = await readFile(join(root, 'docs/assets/readme/SOURCES.md'), 'utf8');
  assert.doesNotMatch(readme, /\/Users\/edy\/|readmetoken123|sk-[A-Za-z0-9]{20,}/, 'README must not expose local paths or tokens');
  assert.match(sources, /脱敏|隐私|privacy/i, 'SOURCES.md must record the privacy checklist');
  assert.doesNotMatch(sources, /sk-[A-Za-z0-9]{20,}/, 'no API keys in SOURCES.md');
});

test('README and split docs have no broken relative links', async () => {
  const files = [
    readmePath,
    join(root, 'docs/usage.md'),
    join(root, 'docs/operations.md'),
    join(root, 'docs/security.md'),
    join(root, 'docs/development.md'),
    join(root, 'docs/wsl.md'),
    join(root, 'docs/assets/readme/SOURCES.md'),
  ];
  for (const file of files) {
    const text = await readFile(file, 'utf8');
    for (const href of relativeLinks(text)) {
      assert.ok(existsSync(resolve(dirname(file), href)), `${file} has broken link: ${href}`);
    }
  }
});
