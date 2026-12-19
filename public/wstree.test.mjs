import test from 'node:test';
import assert from 'node:assert/strict';

import { commonDir, isAncestor, buildWorkspaceTree, nodeTotal, parentPath, hasExpandedWorkspace } from './wstree.js';

const g = (path, extra = {}) => ({ path, pinned: false, exists: true, threads: [], ...extra });
const threads = (n) => Array.from({ length: n }, (_, i) => ({ id: `${n}-${i}` }));
const paths = (nodes) => nodes.map((n) => n.path);

test('isAncestor 只在严格目录祖先生效，按分隔符边界判断', () => {
  assert.equal(isAncestor('/a', '/a/b'), true);
  assert.equal(isAncestor('/a/', '/a/b'), true);
  assert.equal(isAncestor('/', '/a'), true);
  assert.equal(isAncestor('C:\\a', 'C:\\a\\b'), true);
  assert.equal(isAncestor('C:\\a', 'c:/A/b'), true);
  assert.equal(isAncestor('C:/', 'C:/a'), true);
  assert.equal(isAncestor('\\\\server\\share\\a', '//server/share/a/b'), true);
  assert.equal(isAncestor('C:\\a', 'D:\\a\\b'), false);
  assert.equal(isAncestor('/a/b', '/a/bc'), false);
  assert.equal(isAncestor('/a/b', '/a'), false);
  assert.equal(isAncestor('/a', '/a'), false);
  assert.equal(isAncestor('/a', '/a/'), false);
  assert.equal(isAncestor('', '/a'), false);
  assert.equal(isAncestor('/a', ''), false);
});

test('已有父工作区时直接复用，不额外合成节点', () => {
  const roots = buildWorkspaceTree([g('/a/b/c'), g('/a'), g('/a/b'), g('/a/bc')]);
  assert.deepEqual(paths(roots), ['/a']);
  assert.equal(roots[0].synthetic, false);
  assert.deepEqual(paths(roots[0].children), ['/a/b', '/a/bc']);
  assert.deepEqual(paths(roots[0].children[0].children), ['/a/b/c']);
  assert.equal(roots[0].children[1].children.length, 0);
});

test('多个候选祖先时选最长（最近）的父节点', () => {
  const roots = buildWorkspaceTree([g('/a'), g('/a/b'), g('/a/b/c')]);
  assert.equal(roots.length, 1);
  const c = roots[0].children[0].children[0];
  assert.equal(c.path, '/a/b/c');
  assert.equal(parentPath(roots, '/a/b/c'), '/a/b');
});

test('合成总根不显示，单子目录包装层压平', () => {
  const roots = buildWorkspaceTree([
    g('/w/a/x'),
    g('/w/a/y'),
    g('/w/b/c/g/p'),
    g('/w/b/c/g/q'),
  ]);
  assert.deepEqual(paths(roots), ['/w/a', '/w/b/c/g']);
  assert.equal(roots[0].synthetic, true);
  assert.equal(roots[1].synthetic, true);
  assert.deepEqual(paths(roots[0].children), ['/w/a/x', '/w/a/y']);
  assert.deepEqual(paths(roots[1].children), ['/w/b/c/g/p', '/w/b/c/g/q']);
});

test('没有公共目录前缀时各自成根，不合成目录', () => {
  const roots = buildWorkspaceTree([g('/a/x'), g('C:\\y')]);
  assert.deepEqual(paths(roots), ['/a/x', 'C:\\y']);
});

test('兄弟顺序保持输入顺序（置顶块在前由输入决定）', () => {
  const roots = buildWorkspaceTree([
    g('/r/a', { threads: threads(1) }),
    g('/r/a/s1', { pinned: true }),
    g('/r/z'),
    g('/r/a/s2'),
  ]);
  assert.deepEqual(paths(roots), ['/r/a', '/r/z']);
  assert.deepEqual(paths(roots[0].children), ['/r/a/s1', '/r/a/s2']);
});

test('commonDir：最长公共目录前缀，单路径返回自身', () => {
  assert.equal(commonDir(['/Users/edy/workspace/yujinping.top/cdx', '/Users/edy/workspace/nanguang-projects/a']), '/Users/edy/workspace');
  assert.equal(commonDir(['/a/b/c', '/a/b/d']), '/a/b');
  assert.equal(commonDir(['/a/b', '/a/bc']), '/a');
  assert.equal(commonDir(['/a/b/c']), '/a/b/c');
  assert.equal(commonDir(['/a', '/b']), '/');
  assert.equal(commonDir(['C:\\a\\b', 'c:/a/c']), 'C:/a');
  assert.equal(commonDir(['C:\\a', 'C:\\b']), 'C:/');
  assert.equal(commonDir(['C:\\a', 'D:\\a']), '');
  assert.equal(commonDir([]), '');
});

test('分叉合成目录保留：只有 yujinping.top 与 codeup.aliyun.com 两棵树', () => {
  const roots = buildWorkspaceTree([
    g('/Users/edy/workspace/yujinping.top/cdx', { threads: threads(1) }),
    g('/Users/edy/workspace/yujinping.top/dsh-auth', { threads: threads(2) }),
    g('/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/epg/single/single-vue', { threads: threads(1) }),
    g('/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/single/single-kotlin', { threads: threads(1) }),
    g('/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/jiangsu/jiangsu_dx_yk_player', { threads: threads(1) }),
    g('/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/biz/vorrel', { threads: threads(1) }),
  ]);
  assert.deepEqual(paths(roots), [
    '/Users/edy/workspace/yujinping.top',
    '/Users/edy/workspace/nanguang-projects/codeup.aliyun.com',
  ]);
  assert.equal(roots.every((n) => n.synthetic), true);
  assert.deepEqual(paths(roots[0].children), [
    '/Users/edy/workspace/yujinping.top/cdx',
    '/Users/edy/workspace/yujinping.top/dsh-auth',
  ]);
  assert.deepEqual(paths(roots[1].children), [
    '/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/epg/single/single-vue',
    '/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk',
    '/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/biz/vorrel',
  ]);
  const apk = roots[1].children[1];
  assert.equal(apk.synthetic, true);
  assert.deepEqual(paths(apk.children), [
    '/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/single/single-kotlin',
    '/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/jiangsu/jiangsu_dx_yk_player',
  ]);
  assert.equal(roots[0].total, 3);
  assert.equal(roots[1].total, 4);
});

test('真实工作区作为公共祖先时保留为根', () => {
  const roots = buildWorkspaceTree([g('/a', { threads: threads(1) }), g('/a/b', { threads: threads(2) })]);
  assert.deepEqual(paths(roots), ['/a']);
  assert.equal(roots[0].synthetic, false);
  assert.deepEqual(paths(roots[0].children), ['/a/b']);
  assert.equal(roots[0].total, 3);
});

test('只有一条路径时不合成任何节点', () => {
  const roots = buildWorkspaceTree([g('/a/b/c')]);
  assert.deepEqual(paths(roots), ['/a/b/c']);
  assert.equal(roots[0].synthetic, false);
  assert.equal(roots[0].children.length, 0);
});

test('Windows：盘符 / 分隔符 / 大小写归一，多盘各自成森林', () => {
  const roots = buildWorkspaceTree([
    g('c:\\repos\\team-a\\x', { threads: threads(1) }),
    g('C:/Repos/Team-A/y', { threads: threads(2) }),
    g('C:\\repos\\team-b\\z'),
    g('D:\\work\\w'),
  ]);
  assert.deepEqual(paths(roots), [
    'C:/repos/team-a',
    'C:\\repos\\team-b\\z',
    'D:\\work\\w',
  ]);
  assert.equal(roots[0].synthetic, true);
  assert.deepEqual(paths(roots[0].children), ['c:\\repos\\team-a\\x', 'C:/Repos/Team-A/y']);
  assert.equal(roots[0].total, 3);
  assert.equal(roots[1].synthetic, false);
  assert.equal(roots[2].synthetic, false);
});

test('UNC 共享根不显示，按共享内分叉组织', () => {
  const roots = buildWorkspaceTree([
    g('\\\\server\\share\\a\\x'),
    g('\\\\server\\share\\a\\y'),
    g('\\\\server\\share\\b\\z'),
  ]);
  assert.deepEqual(paths(roots), ['//server/share/a', '\\\\server\\share\\b\\z']);
  assert.equal(roots[0].synthetic, true);
  assert.deepEqual(paths(roots[0].children), ['\\\\server\\share\\a\\x', '\\\\server\\share\\a\\y']);
});

test('POSIX 服务器路径：根不显示，分叉目录成树', () => {
  const roots = buildWorkspaceTree([
    g('/srv/team-a/app1'),
    g('/srv/team-a/app2'),
    g('/opt/tool'),
  ]);
  assert.deepEqual(paths(roots), ['/srv/team-a', '/opt/tool']);
  assert.equal(roots[0].synthetic, true);
  assert.equal(roots[1].synthetic, false);
});

test('total 汇总自身与后代会话数', () => {
  const roots = buildWorkspaceTree([g('/a', { threads: threads(1) }), g('/a/b', { threads: threads(2) }), g('/a/b/c', { threads: threads(1) })]);
  assert.equal(roots[0].total, 4);
  assert.equal(roots[0].children[0].total, 3);
  assert.equal(roots[0].children[0].children[0].total, 1);
  assert.equal(nodeTotal(roots[0]), 4);
});

test('parentPath：根返回 null，子节点返回父路径，未知路径 undefined', () => {
  const roots = buildWorkspaceTree([g('/a'), g('/a/b')]);
  assert.equal(parentPath(roots, '/a'), null);
  assert.equal(parentPath(roots, '/a/b'), '/a');
  assert.equal(parentPath(roots, '/nope'), undefined);
});

test('空输入返回空数组', () => {
  assert.deepEqual(buildWorkspaceTree([]), []);
  assert.deepEqual(buildWorkspaceTree(null), []);
});

test('hasExpandedWorkspace：只有可见且展开的真实工作区才算打开', () => {
  const leaf = (path, expanded) => ({ path, synthetic: false, children: [], expanded });
  const roots = [
    { path: '/group', synthetic: true, expanded: true, children: [leaf('/group/a', false), leaf('/group/b', false)] },
  ];
  const isExpanded = (p) => p === '/group' || p === '/group/b';
  assert.equal(hasExpandedWorkspace(roots, (p) => p === '/group'), false, '只展开合成目录不算');
  assert.equal(hasExpandedWorkspace(roots, isExpanded), true);
  assert.equal(hasExpandedWorkspace(roots, (p) => p === '/group' || p === '/group/a'), true);
  assert.equal(hasExpandedWorkspace(roots, (p) => p === '/group/a'), false, '父目录收起时子节点不可见');
  assert.equal(hasExpandedWorkspace(roots, () => false), false, '全部收起');
  assert.equal(hasExpandedWorkspace(roots, () => true), true);
  assert.equal(hasExpandedWorkspace([], () => true), false);
  assert.equal(hasExpandedWorkspace(null, () => true), false);
});

test('rowKey/diffRows：稳定键与增删移动的最小差集', async () => {
  const { rowKey, diffRows } = await import('./wstree.js');
  assert.equal(rowKey({ path: '/a' }), '/a');
  assert.equal(rowKey(null), '');
  const d = diffRows(['/a', '/b', '/c'], ['/c', '/a', '/d']);
  assert.deepEqual(d.removed, ['/b']);
  assert.deepEqual(d.added, ['/d']);
  assert.deepEqual(d.kept, ['/c', '/a']);
  assert.deepEqual(d.moved, ['/c', '/a']);
  const same = diffRows(['/a', '/b'], ['/a', '/b']);
  assert.deepEqual(same.moved, []);
  assert.deepEqual(same.removed, []);
  assert.deepEqual(same.added, []);
  assert.deepEqual(diffRows(null, ['/a']).added, ['/a']);
});

test('treeFlatten 按视觉顺序（子目录在前，再本层会话）展平会话 id', async () => {
  const { treeFlatten } = await import('./wstree.js');
  const tree = [
    { path: '/a', threads: [{ id: 'a1' }, { id: 'a2' }], children: [
      { path: '/a/b', threads: [{ id: 'b1' }], children: [] },
    ] },
    { path: '/c', threads: [{ id: 'c1' }], children: [] },
  ];
  assert.deepEqual(treeFlatten(tree), ['b1', 'a1', 'a2', 'c1']);
  assert.deepEqual(treeFlatten(null), []);
});
