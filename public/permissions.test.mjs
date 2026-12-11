import test from 'node:test';
import assert from 'node:assert/strict';

import { DEFAULT_PERMISSION, defaultPermissionOf } from './permissions.js';

test('defaultPermissionOf：三个合法值原样返回', () => {
  assert.equal(defaultPermissionOf({ defaultPermission: 'read-only' }), 'read-only');
  assert.equal(defaultPermissionOf({ defaultPermission: 'workspace-write' }), 'workspace-write');
  assert.equal(defaultPermissionOf({ defaultPermission: 'full-access' }), 'full-access');
});

test('defaultPermissionOf：缺失、空串、未知值都回落到默认权限', () => {
  assert.equal(DEFAULT_PERMISSION, 'workspace-write');
  assert.equal(defaultPermissionOf(undefined), DEFAULT_PERMISSION);
  assert.equal(defaultPermissionOf(null), DEFAULT_PERMISSION);
  assert.equal(defaultPermissionOf({}), DEFAULT_PERMISSION);
  assert.equal(defaultPermissionOf({ defaultPermission: '' }), DEFAULT_PERMISSION);
  assert.equal(defaultPermissionOf({ defaultPermission: 'yolo' }), DEFAULT_PERMISSION);
  assert.equal(defaultPermissionOf({ defaultPermission: 42 }), DEFAULT_PERMISSION);
});
