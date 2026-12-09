# v0.9.8 — 2026-12-09

## 新增

- 回复正文里的本轮新增产物文件名变成链接：点击默认在 cdx 右栏预览，Markdown 渲染、图片直出、代码高亮
- 右栏不认识的文件（PDF / 压缩包 / 二进制 / 未知扩展名 / 工作区外 / 超大 / 已删除）在链接后就地显示「打开方式」，弹层与右栏文件树右键同一个菜单
- 右键产物链接同样弹出「添加到会话 / 打开文件 / Finder」菜单；右栏错误页与图片加载失败也提供「打开方式」
- 历史回放、流式完成后晚到的 `fileChange` 都会重新挂链；deepseek 泄漏在正文里的 think 标记只对 answer 部分挂链

## 实现

- 新增 `public/artifacts.js` 纯函数：路径归一化、turn 产物汇总、右栏预览分类、候选词生成、文本匹配
- 新增 15 个 `node --test` 单测；CI web 任务加入 `public/artifacts.test.mjs`
- `public/app.js` 以 `_turnId` 为作用域缓存产物集合，最终回答渲染时先挂产物链再跑 `path:line` 外链，二者不嵌套
- 链接与「打开方式」全部走 `textContent` / `setAttribute`，外部打开仍受 `/api/open` 白名单约束

## 修复

- 复制消息时保留段落换行，同时剔除「打开方式」按钮文案

## 升级

```bash
curl -fsSL https://raw.githubusercontent.com/yujinping/cdx/master/install.sh | bash
cdx restart
```

已有安装也可以直接下载本次 Release 的 `cdx-<os>-<arch>` 与 `SHA256SUMS`，校验后替换二进制。
