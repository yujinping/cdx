import test from 'node:test';
import assert from 'node:assert/strict';

import {
  DEFAULT_PERMISSION, PERMISSION_PRESETS, permissionPreset, presetFromPolicy, sandboxPolicyFor,
} from '../public/permissions.js';

test('permission presets follow the DSH three-mode model', () => {
  assert.equal(DEFAULT_PERMISSION, 'workspace-write');
  assert.deepEqual(PERMISSION_PRESETS.map((p) => p.value), ['read-only', 'workspace-write', 'full-access']);
  assert.deepEqual(PERMISSION_PRESETS.map((p) => p.label), ['仅可查看', '工作区内修改', '完全权限']);
  assert.equal(PERMISSION_PRESETS.filter((p) => p.danger).length, 1);
});

test('only full access drops the approval prompt', () => {
  assert.equal(permissionPreset('read-only').approval, 'on-request');
  assert.equal(permissionPreset('workspace-write').approval, 'on-request');
  assert.equal(permissionPreset('full-access').approval, 'never');
});

test('sandboxPolicyFor maps every preset onto the app-server shape', () => {
  assert.deepEqual(sandboxPolicyFor('read-only'), { type: 'readOnly' });
  assert.deepEqual(sandboxPolicyFor('workspace-write'), { type: 'workspaceWrite' });
  assert.deepEqual(sandboxPolicyFor('full-access'), { type: 'dangerFullAccess' });
});

test('unknown preset values fall back to workspace-write', () => {
  assert.equal(permissionPreset('yolo').value, 'workspace-write');
  assert.deepEqual(sandboxPolicyFor('yolo'), { type: 'workspaceWrite' });
});

test('presetFromPolicy understands string and object sandbox values', () => {
  assert.equal(presetFromPolicy('readOnly'), 'read-only');
  assert.equal(presetFromPolicy({ type: 'readOnly' }), 'read-only');
  assert.equal(presetFromPolicy('workspaceWrite'), 'workspace-write');
  assert.equal(presetFromPolicy({ type: 'dangerFullAccess' }), 'full-access');
  assert.equal(presetFromPolicy(undefined, 'never'), 'full-access');
  assert.equal(presetFromPolicy(undefined, 'on-request'), 'workspace-write');
});