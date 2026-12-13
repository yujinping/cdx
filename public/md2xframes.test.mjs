import test from 'node:test';
import assert from 'node:assert/strict';

import { md2xPreviewURL, md2xLinkTarget, md2xSandbox } from './md2xframes.js';

test('预览 URL：编码参数，theme 缺省 dark，带 nonce', () => {
  assert.equal(
    md2xPreviewURL({ cwd: '/w', path: '/w/a b.md', theme: 'light', nonce: '123' }),
    '/api/md2x/preview?cwd=%2Fw&path=%2Fw%2Fa+b.md&theme=light&v=123',
  );
  assert.equal(
    md2xPreviewURL({ cwd: '/w', path: '/w/x.md' }),
    '/api/md2x/preview?cwd=%2Fw&path=%2Fw%2Fx.md&theme=dark',
  );
  assert.equal(
    md2xPreviewURL({ cwd: '/w', path: '/w/x.md', theme: 'blue' }),
    '/api/md2x/preview?cwd=%2Fw&path=%2Fw%2Fx.md&theme=dark',
  );
});

test('沙箱固定为 allow-scripts + popups，绝不含 allow-same-origin', () => {
  const s = md2xSandbox();
  assert.match(s, /allow-scripts/);
  assert.match(s, /allow-popups/);
  assert.ok(!s.includes('allow-same-origin'));
});

test('链接解析：同目录与 ../', () => {
  assert.deepEqual(md2xLinkTarget('guide.md', '/w/docs/a.md', ['/w']), { absPath: '/w/docs/guide.md', anchor: '' });
  assert.deepEqual(md2xLinkTarget('../b.md#install', '/w/docs/a.md', ['/w']), { absPath: '/w/b.md', anchor: 'install' });
  assert.deepEqual(md2xLinkTarget('./sub/c.markdown', '/w/docs/a.md', ['/w']), { absPath: '/w/docs/sub/c.markdown', anchor: '' });
  assert.deepEqual(md2xLinkTarget('../../w2/x.mdx', '/w/docs/a.md', ['/w', '/w2']), { absPath: '/w2/x.mdx', anchor: '' });
});

test('链接解析：越界、外链、非文档返回 null', () => {
  assert.equal(md2xLinkTarget('../../etc/passwd', '/w/docs/a.md', ['/w']), null);
  assert.equal(md2xLinkTarget('/w/../../etc/hosts.md', '/w/docs/a.md', ['/w']), null);
  assert.equal(md2xLinkTarget('https://example.com/x.md', '/w/docs/a.md', ['/w']), null);
  assert.equal(md2xLinkTarget('mailto:a@b.c', '/w/docs/a.md', ['/w']), null);
  assert.equal(md2xLinkTarget('//cdn.example.com/x.md', '/w/docs/a.md', ['/w']), null);
  assert.equal(md2xLinkTarget('#top', '/w/docs/a.md', ['/w']), null);
  assert.equal(md2xLinkTarget('image.png', '/w/docs/a.md', ['/w']), null);
  assert.equal(md2xLinkTarget('data:text/html,hi', '/w/docs/a.md', ['/w']), null);
});

test('链接解析：工作区根带尾斜杠也能匹配', () => {
  assert.deepEqual(md2xLinkTarget('b.md', '/w/docs/a.md', ['/w/']), { absPath: '/w/docs/b.md', anchor: '' });
});
