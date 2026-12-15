const SHORT_COMMANDS = new Set([
  '好', '好的', '可以', '行', '继续', '批准', '同意', '确认', '是', '是的', '收到',
  'ok', 'okay', 'yes', 'continue', 'approve', 'approved', 'confirm', 'confirmed',
  'go ahead', 'please go ahead', 'proceed',
]);

export function shouldKeepTitle({ text = '', enabled = true, hasAttachments = false } = {}) {
  if (!enabled || hasAttachments) return false;
  const raw = String(text).trim();
  if (!raw || raw.includes('```') || raw.includes('~~~') || /(?:^|\n)\s*>/m.test(raw)) return false;
  const normalized = raw
    .replace(/\s+/g, ' ')
    .replace(/^[，。.!！?？、,;；:：…]+|[，。.!！?？、,;；:：…]+$/g, '')
    .toLocaleLowerCase();
  return SHORT_COMMANDS.has(normalized);
}
