# 预览头部文件操作菜单 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把文件与改动预览头部改成统一文件操作菜单，并复用现有文件菜单完成添加 `@` 引用和选择打开方式。

**Architecture:** 两个预览头部使用同一种“文件轮廓 + 三个操作点”按钮；点击后通过 `fileTabPath` 取得真实文件路径，再交给现有 `fileMenuItems` 和 `openCtxMenu`。菜单关闭时复用现有状态复位逻辑。

**Tech Stack:** 原生 HTML/CSS/ES modules、Node.js `node:test`

**Spec:** `docs/superpowers/specs/2026-12-17-preview-file-actions-menu.md`

## Global Constraints

- 所有端使用同一个按钮、同一套菜单和同样的行为，不按设备或输入方式分支。
- 菜单直接复用 `fileMenuItems`，不复制菜单项或新增单独的文件引用按钮。
- 不自动展开、定位或滚动文件树，不关闭当前预览。
- “添加到会话”只插入并聚焦输入框，不发送消息。

## Review Focus

- 改动预览要操作工作区里的真实文件，不能把相对路径直接当成绝对路径。
- 点击预览头部按钮不能继续走原来的直接打开逻辑。
- 通过动作、外部点击、Escape、窗口失焦或尺寸变化关闭菜单后，`aria-expanded` 要复位。
- “添加到会话”必须沿用其他文件入口的相对路径、焦点和提示行为。
- 没有有效文件路径时不能打开空菜单或改变按钮状态。

### Task 1: 替换两个预览头部按钮

**Files:**
- Modify: `public/index.html`
- Modify: `public/style.css`
- Test: `public/preview-file-actions-menu.test.mjs`

- [x] **Step 1: 写失败测试**

读取 `index.html`，验证文件预览和改动预览各有一个 `fp-file-actions mini` 按钮，包含 `aria-haspopup="menu"`、`aria-expanded="false"` 和“文件操作”文案；按钮内是文档轮廓加三个圆点的 SVG，不再出现直接打开箭头和旧按钮 ID。

- [x] **Step 2: 运行测试确认失败**

Run: `node --test public/preview-file-actions-menu.test.mjs`

Expected: 仍是旧的直接打开按钮，测试失败。

- [x] **Step 3: 实现按钮与图标**

把 `fp-diff-open`、`fp-view-open` 换成 `fp-diff-menu`、`fp-view-menu`，保留原位置和 `.mini` 尺寸，加入共用文件操作图标与菜单无障碍属性。用局部 CSS 保证 SVG 与按钮内容盒对齐。

- [x] **Step 4: 运行测试确认通过**

Run: `node --test public/preview-file-actions-menu.test.mjs`

Expected: 按钮结构断言通过。

### Task 2: 两个按钮接入统一文件菜单

**Files:**
- Modify: `public/app.js`
- Test: `public/preview-file-actions-menu.test.mjs`

- [x] **Step 1: 写失败测试**

验证 `openFpFileActions(button, tab)` 用 `fileTabPath(tab, state.cwd)` 解析路径，并调用 `fileMenuItems(file)`；两个新按钮都调用该函数。验证旧的直接调用不再绑定到预览头部按钮，且 `hideCtxMenu()` 会复位 `.fp-file-actions` 的 `aria-expanded`。

- [x] **Step 2: 运行测试确认失败**

Run: `node --test public/preview-file-actions-menu.test.mjs`

Expected: 新按钮尚未绑定，测试失败。

- [x] **Step 3: 实现菜单入口**

新增 `openFpFileActions(button, tab)`：取得有效文件路径后先复位旧菜单，设置当前按钮展开态，并以按钮位置调用 `openCtxMenu(..., fileMenuItems(file))`。给 `fp-diff-menu` 和 `fp-view-menu` 绑定该方法；移除两项旧直接打开监听。将 `.fp-file-actions` 加入统一的菜单状态复位选择器。

- [x] **Step 4: 运行测试确认通过**

Run: `node --test public/preview-file-actions-menu.test.mjs`

Expected: 共用菜单接线与状态复位断言通过。

### Task 3: 验证已有文件操作和整体回归

**Files:**
- Verify only

- [x] **Step 1: 运行全部前端测试**

Run: `node --test public/*.test.mjs`

Expected: 全部通过；现有文件菜单、`@` 补全和标签行为不变。

- [x] **Step 2: 检查差异与空白错误**

Run: `git diff --check && git diff -- public/index.html public/style.css public/app.js public/preview-file-actions-menu.test.mjs`

Expected: 只包含预览按钮、共用菜单接线和测试，没有自动定位或设备分支。
