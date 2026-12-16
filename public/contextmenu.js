export function editMenuState({ selectionStart, selectionEnd, readOnly, disabled, canPaste }) {
  const selected = Number.isFinite(selectionStart)
    && Number.isFinite(selectionEnd)
    && selectionStart !== selectionEnd;
  const locked = Boolean(disabled || readOnly);
  return {
    cut: selected && !locked,
    copy: selected && !disabled,
    paste: !locked && Boolean(canPaste),
  };
}

export function useNativeContextMenu(pointerType, coarsePointer) {
  return pointerType === 'touch' || Boolean(coarsePointer);
}

function boundedRange(value, start, end) {
  const length = String(value).length;
  const a = Math.max(0, Math.min(length, Number.isFinite(start) ? start : length));
  const b = Math.max(a, Math.min(length, Number.isFinite(end) ? end : a));
  return [a, b];
}

export function replaceTextRange(value, start, end, inserted) {
  const text = String(value);
  const [a, b] = boundedRange(text, start, end);
  const addition = String(inserted);
  return {
    value: text.slice(0, a) + addition + text.slice(b),
    caret: a + addition.length,
  };
}

export function deleteTextRange(value, start, end) {
  return replaceTextRange(value, start, end, '').value
    ? { ...replaceTextRange(value, start, end, ''), caret: boundedRange(value, start, end)[0] }
    : { value: String(value), caret: boundedRange(value, start, end)[0] };
}

/** 与 /api/upload 白名单、addFiles() 过滤规则保持一致。 */
export const PASTE_IMAGE_TYPES = ['image/png', 'image/jpeg', 'image/gif', 'image/webp'];

const PASTE_IMAGE_EXTS = {
  'image/png': 'png',
  'image/jpeg': 'jpg',
  'image/gif': 'gif',
  'image/webp': 'webp',
};

/** 解析 ClipboardItem 列表：每个 item 只取第一个受支持的图片类型，text/plain 只记是否存在。 */
export function clipboardPastePlan(items) {
  const plan = { images: [], text: false, unsupported: 0 };
  for (const item of items || []) {
    const types = [...(item?.types || [])].map((type) => String(type).toLowerCase());
    const imageType = types.find((type) => PASTE_IMAGE_TYPES.includes(type));
    if (imageType) plan.images.push({ item, type: imageType });
    else if (types.some((type) => type.startsWith('image/'))) plan.unsupported += 1;
    if (types.includes('text/plain')) plan.text = true;
  }
  return plan;
}

/** 附件显示名：单张 clipboard.<ext>，同一次多张按 clipboard-<n>.<ext> 编号。 */
export function clipboardImageName(type, index, total) {
  const ext = PASTE_IMAGE_EXTS[type] || 'png';
  return total > 1 ? `clipboard-${index + 1}.${ext}` : `clipboard.${ext}`;
}
