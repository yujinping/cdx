// 解析模型正文里泄漏的 ` thinking…` 片段。
// deepseek 一类模型会把思维链直接写进 agentMessage.text，并可能带残缺闭合标签
// （实测见过 `</thin>`），这里统一拆成「思考」与「回答」两段。

const OPEN = /<think\b[^>]*>/i;
const CLOSE = /<\/think\b[^>]*>|<\/thin[^>]*>/i;

/**
 * @param {string} text 原始正文
 * @returns {{thinking:string, answer:string, hasThink:boolean, open:boolean}}
 *   open=true 表示最后一个 think 块还没闭合（流式中）。
 */
export function splitThink(text) {
  const src = String(text ?? '');
  if (!OPEN.test(src) && !CLOSE.test(src)) {
    return { thinking: '', answer: src, hasThink: false, open: false };
  }
  let rest = src;
  const blocks = [];
  let open = false;
  for (let guard = 0; guard < 50; guard++) {
    const m = OPEN.exec(rest);
    if (!m) break;
    const afterOpen = rest.slice(m.index + m[0].length);
    const c = CLOSE.exec(afterOpen);
    if (!c) {
      blocks.push(afterOpen);
      rest = rest.slice(0, m.index);
      open = true;
      break;
    }
    blocks.push(afterOpen.slice(0, c.index));
    rest = rest.slice(0, m.index) + afterOpen.slice(c.index + c[0].length);
  }
  // 没有开标签、只剩孤立闭合标签：当作噪声删掉。
  const answer = rest.replace(/<\/think\b[^>]*>/gi, '').replace(/<\/thin[^>]*>/gi, '').trim();
  const thinking = blocks.join('\n\n').trim();
  return { thinking, answer, hasThink: !!thinking || open, open };
}

/** 正文里是否夹带 think 片段（流式热路径用，避免每次解析）。 */
export function hasThinkMarkup(text) {
  const s = String(text ?? '');
  return OPEN.test(s) || CLOSE.test(s);
}

/** 流式时给一个「思考中」的紧凑预览：取最后一行。 */
export function thinkPreview(thinking, max = 90) {
  const lines = String(thinking || '').split('\n').map((l) => l.trim()).filter(Boolean);
  const tail = lines.length ? lines[lines.length - 1] : '';
  return tail.length > max ? tail.slice(0, max) + '…' : tail;
}

/** 思考内容字数（去掉空白）。 */
export function thinkChars(thinking) {
  return String(thinking || '').replace(/\s+/g, '').length;
}
