import test from 'node:test';
import assert from 'node:assert/strict';

import {
  validMcpName, splitCommandLine, parseMcpTarget, buildMcpAddArgs,
} from '../server/lib/mcp.mjs';

test('MCP server names are restricted to a safe character set', () => {
  assert.equal(validMcpName('github'), true);
  assert.equal(validMcpName('my.server_2'), true);
  assert.equal(validMcpName('../evil'), false);
  assert.equal(validMcpName('a b'), false);
  assert.equal(validMcpName(''), false);
  assert.equal(validMcpName('-dash'), false);
});

test('command lines honour quotes and backslashes', () => {
  assert.deepEqual(splitCommandLine('npx -y server /tmp'), ['npx', '-y', 'server', '/tmp']);
  assert.deepEqual(splitCommandLine('sh -c "echo a b"'), ['sh', '-c', 'echo a b']);
  assert.deepEqual(splitCommandLine("cmd --flag 'x y'"), ['cmd', '--flag', 'x y']);
  assert.deepEqual(splitCommandLine('/path/with\\ space/bin'), ['/path/with space/bin']);
  assert.throws(() => splitCommandLine('cmd "unclosed'), /引号/);
});

test('target field accepts URLs or commands', () => {
  assert.deepEqual(parseMcpTarget('https://example.com/mcp'), { url: 'https://example.com/mcp' });
  assert.deepEqual(parseMcpTarget('npx -y @scope/server'), { command: ['npx', '-y', '@scope/server'] });
  assert.throws(() => parseMcpTarget(''), /填写/);
  assert.throws(() => parseMcpTarget('ftp://example.com'), /http\/https|MCP 地址/);
});

test('add argv is built for stdio and HTTP servers', () => {
  assert.deepEqual(
    buildMcpAddArgs('github', { command: ['npx', '-y', 'server'], env: { TOKEN: 'x' } }),
    ['mcp', 'add', 'github', '--', 'npx', '-y', 'server', '--env', 'TOKEN=x'],
  );
  assert.deepEqual(
    buildMcpAddArgs('remote', { url: 'https://mcp.example.com/sse' }),
    ['mcp', 'add', 'remote', '--url', 'https://mcp.example.com/sse'],
  );
  assert.throws(() => buildMcpAddArgs('bad name', { url: 'https://x' }), /名称/);
  assert.throws(() => buildMcpAddArgs('ok', {}), /缺少/);
  assert.throws(() => buildMcpAddArgs('ok', { command: ['x'], env: { 'BAD-KEY': 'v' } }), /环境变量/);
});
