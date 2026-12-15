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
