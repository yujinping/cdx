import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const readApp = () => readFile(new URL('./app.js', import.meta.url), 'utf8');

function between(source, start, end) {
  const at = source.indexOf(start);
  assert.ok(at >= 0, `缺少片段：${start}`);
  const tail = source.slice(at + start.length);
  const stop = tail.indexOf(end);
  assert.ok(stop >= 0, `缺少结束片段：${end}`);
  return source.slice(at, at + start.length + stop);
}

test('使用终端打开调用独立服务端接口并显示失败原因', async () => {
  const js = await readApp();
  const block = between(js, 'async function openInTerminal(', '\nasync function openWith(');
  assert.match(block, /api\('\/api\/open-terminal', \{ path: file \}\)/);
  assert.match(block, /if \(!j\.ok\) throw new Error/);
  assert.match(block, /toast\(err\.message \|\| '打开终端失败'\)/);
});

test('文件和目录菜单只在显式启用时加入终端项', async () => {
  const js = await readApp();
  const fileItems = between(js, 'function fileMenuItems(', '\nconst WS_PIN_SVG');
  assert.match(fileItems, /function fileMenuItems\(file, \{ terminal = false \} = \{\}\)/);
  assert.match(fileItems, /\.\.\.\(terminal \? \[terminalMenuItem\(file\)\] : \[\]\)/);
  assert.ok(fileItems.indexOf("label: '打开文件'") < fileItems.indexOf('terminalMenuItem(file)'));
  assert.ok(fileItems.indexOf('terminalMenuItem(file)') < fileItems.indexOf('...pathMenuItems(file)'));

  const dirItems = between(js, 'function dirMenuItems(', '\nasync function setWorkspacePinned');
  assert.match(dirItems, /function dirMenuItems\(dir, withPin = false, \{ terminal = false \} = \{\}\)/);
  assert.match(dirItems, /\.\.\.\(terminal \? \[terminalMenuItem\(dir\)\] : \[\]\)/);
  assert.ok(dirItems.indexOf('terminalMenuItem(dir)') < dirItems.indexOf('absolutePathMenuItem(dir)'));

  const wsItems = between(js, 'function wsMenuItems(', '\nfunction wsNodeOf');
  assert.match(wsItems, /function wsMenuItems\(dir, removable = true, options = \{\}\)/);
  assert.match(wsItems, /dirMenuItems\(dir, true, options\)/);
});

test('文件树和文件标签右键显式启用终端项', async () => {
  const js = await readApp();
  const treeMenu = between(js, "$('#fp-tree').addEventListener('contextmenu'", "$('#messages').addEventListener('contextmenu'");
  assert.match(treeMenu, /dirMenuItems\(row\.dataset\.path, false, \{ terminal: true \}\)/);
  assert.match(treeMenu, /fileMenuItems\(row\.dataset\.path, \{ terminal: true \}\)/);

  // 文件预览 / 改动预览标签已经搬到会话区 tab 栏：右键菜单在 bindAgentTabs 里
  const box = between(js, 'function bindAgentTabs(', '\nfunction ');
  const tabMenu = between(box, "box.addEventListener('contextmenu'", "box.addEventListener('keydown'");
  assert.match(tabMenu, /fileTabPath\(convoTabById/);
  assert.match(tabMenu, /fileMenuItems\(path, \{ terminal: true \}\)/);
  assert.doesNotMatch(tabMenu, /activateConvoTab|closeConvoTab/);
  const tabKeys = between(box, "box.addEventListener('keydown'", "// 外部关闭");
  assert.match(tabKeys, /fileMenuItems\(path, \{ terminal: true \}\)/);
});

test('左侧工作区目录节点右键打开工作区菜单并启用终端项', async () => {
  const js = await readApp();
  const block = between(js, "tree.addEventListener('contextmenu'", "tree.addEventListener('pointerdown'");
  assert.match(block, /e\.target\.closest\('\.ws-row\[data-path\]'\)/);
  assert.match(block, /e\.preventDefault\(\)/);
  assert.match(block, /wsMenuItems\(row\.dataset\.path, !wsNodeOf\(row\.dataset\.path\)\?\.synthetic, \{ terminal: true \}\)/);
  assert.doesNotMatch(block, /thread-item/);
});

test('其他共用菜单和入口保持不变', async () => {
  const js = await readApp();
  const preview = between(js, 'function openFpFileActions(', '\nasync function openInTerminal(');
  assert.match(preview, /fileMenuItems\(file\)/);
  assert.doesNotMatch(preview, /terminal:\s*true/);

  const treeClick = between(js, "$('#fp-tree').addEventListener('click'", "$('#fp-tree').addEventListener('contextmenu'");
  assert.doesNotMatch(treeClick, /terminal:\s*true/);

  const wsClick = between(js, "tree.addEventListener('click'", "$('#thread-menu').addEventListener('click'");
  assert.doesNotMatch(wsClick, /terminal:\s*true/);
});
