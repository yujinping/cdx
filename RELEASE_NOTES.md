# v0.10.2 — 2026-12-10

## 修复

- **任务切换器的菜单被后面的层盖住**。菜单原本挂在 `#topbar` 内部，而 topbar 为了毛玻璃效果带了 `backdrop-filter`，这会形成层叠上下文：菜单的 `z-index` 只能在这个上下文里生效，后面绘制的消息区、右侧文件栏因此能压在它上面
- 现在把切换器整个挪到 `#main` 上，用 `position: absolute; top: 14px; right: 100px; z-index: 50` 摆在原位，菜单跟着它一起脱离了 topbar 的层叠上下文
- 同一处改动顺带修好移动端：菜单在窄屏用 `position: fixed`，此前因为 `backdrop-filter` 祖先，包含块是 topbar 而不是视口；现在正常了
- 触发器位置、尺寸、外观都没变

## 验证

- 无头 Chrome 跑了 4 个视口组合（1280 / 1024 / 480，右侧栏开与关），菜单四个角与顶边的 `elementFromPoint` 都命中菜单本身，且距触发器固定 6px，无裁剪
- 点击开、点击关、点外部关闭、`Alt+T`、`Esc` 五个动作仍全部正常
- 前端单测 64/64 通过

## 升级

```
cdx stop && cdx start
```
