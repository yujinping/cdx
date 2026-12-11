/**
 * Permission presets shared by the browser UI and the unit tests.
 *
 * The composer exposes ONE permission control, following DSH Web: sandbox and
 * approval policy are folded into a small set of understandable modes instead
 * of two raw selects. Each preset maps onto the `thread/start` fields the
 * Codex app-server understands.
 */

export const DEFAULT_PERMISSION = 'workspace-write';

export const PERMISSION_PRESETS = Object.freeze([
  {
    value: 'read-only',
    label: '仅可查看',
    desc: '只能读取、搜索和浏览，不能修改文件',
    sandbox: 'read-only',
    approval: 'on-request',
  },
  {
    value: 'workspace-write',
    label: '工作区内修改',
    desc: '可以修改当前工作区，敏感操作会先询问',
    sandbox: 'workspace-write',
    approval: 'on-request',
  },
  {
    value: 'full-access',
    label: '完全权限',
    desc: '不受工作区限制，可读写任意文件、访问网络，且不再询问',
    sandbox: 'danger-full-access',
    approval: 'never',
    danger: true,
  },
]);

/** Global default for new sessions, falling back when unset or unknown. */
export function defaultPermissionOf(settings) {
  const value = settings?.defaultPermission;
  return PERMISSION_PRESETS.some((p) => p.value === value) ? value : DEFAULT_PERMISSION;
}

/** Resolve a preset by machine value, falling back to the default mode. */
export function permissionPreset(value) {
  return PERMISSION_PRESETS.find((p) => p.value === value)
    || PERMISSION_PRESETS.find((p) => p.value === DEFAULT_PERMISSION);
}

/** App-server `sandboxPolicy` object for a preset value. */
export function sandboxPolicyFor(value) {
  const { sandbox } = permissionPreset(value);
  if (sandbox === 'danger-full-access') return { type: 'dangerFullAccess' };
  if (sandbox === 'read-only') return { type: 'readOnly' };
  return { type: 'workspaceWrite' };
}

/**
 * Map a thread's persisted (sandbox, approval) pair back onto a preset.
 * Unknown or custom combinations fall back to the closest preset so the
 * composer always shows a meaningful mode.
 */
export function presetFromPolicy(sandbox, approval) {
  const raw = typeof sandbox === 'string' ? sandbox : sandbox?.type;
  if (raw === 'danger-full-access' || raw === 'dangerFullAccess') return 'full-access';
  if (raw === 'read-only' || raw === 'readOnly') return 'read-only';
  if (raw === 'workspace-write' || raw === 'workspaceWrite') return 'workspace-write';
  if (approval === 'never') return 'full-access';
  return DEFAULT_PERMISSION;
}
