# 工作区树裁剪：不显示合成总根与单子目录包装层

## 1. 问题

当前 `buildWorkspaceTree` 把全部路径的公共父目录也建成节点，并保留所有中间目录。真实工作区（2026-12-15）会被渲染成：

```
workspace                    ← /Users/edy/workspace，合成总根
├── yujinping.top            ← 合成目录，4 个工作区
│   ├── cdx
│   ├── dsh-auth
│   ├── agents-skills
│   └── md2x
└── nanguang-projects        ← 合成目录，只有 1 个孩子，纯包装层
    └── codeup.aliyun.com    ← 合成目录，5 个工作区分支
        ├── epg/single/single-vue
        ├── apk/single/single-kotlin
        ├── apk/jiangsu/jiangsu_dx_yk_player
        ├── biz/vorrel
        └── nan-guang-work-report
```

`workspace` 和 `nanguang-projects` 都不表达分组信息，用户要求只保留有意义的聚合目录。

## 2. 规则（与平台、目录名无关）

树只表达「工作区集合的分叉结构」，不表达完整路径。规则只看路径包含关系和「是否在工作区列表里」，**不看名字**（不识别 `workspace`、不识别域名、不依赖 home 目录）：

1. **真实节点**：工作区列表里的每个目录（保存的工作区，以及有会话的当前 / 历史目录）永远是真实节点，即使它是其他工作区的祖先或只有一个子节点。树的输入与「按工作区」模式完全相同，切换显示方式不会改变出现哪些工作区。
2. **合成节点只在分叉时显示**：为连接路径而补的合成目录，若最终只有 1 个子节点（真实工作区或子树），则压平它，把子节点提升到父级；递归到不再变化。结果：`nanguang-projects → codeup.aliyun.com` 压成 `codeup.aliyun.com`，`epg/single/single-vue` 压成 `single-vue`，`biz/vorrel` 压成 `vorrel`。
3. **不显示合成总根**：每个卷（POSIX `/`、Windows 盘符 `C:`、UNC `\\server\share`）内，压平后如果最外层节点是合成目录（它不是工作区列表里的真实目录），就不显示它，把它的各个孩子直接作为顶级树。结果：`/Users/edy/workspace`、`/`、`C:/`、`\\server\share` 这类纯容器不会出现。
4. **分叉仍保留**：合成目录有 ≥ 2 个子分支时保留为折叠节点（如 `yujinping.top`、`codeup.aliyun.com`、`codeup.aliyun.com/apk`）。
5. **按卷各自成森林**：不同卷（不同盘符、不同 UNC 共享、跨卷路径）不合成公共父目录；每个卷独立按 2–4 规则裁剪，结果合并为顶级树列表。Windows 上 `\` 与 `/` 等价、盘符统一大写、路径段不区分大小写比较（保留原始大小写显示）；按路径段边界合并，`C:/a` 不会当成 `C:/ab` 的祖先。
6. **显式保存的根保留**：如果用户真的把 `/`、`C:\` 或某个容器目录保存为工作区，它是真实节点，按规则 1 保留（该目录的会话可见）。
7. 树的排序、置顶、`⋯` 菜单、`＋`、折叠、拖拽约束不变；合成节点仍不写入 `workspaces.json`，不可拖拽、不可作为放置目标。
8. **视觉区分**：合成树节点在名称前加一个 13px 文件夹图标（展开为打开态、折叠为合上态，`fill: currentColor`，颜色 `--muted-2`）；真实工作区行不加图标，保留较亮的 `--text-dim` 与 550 字重。即「有文件夹图标 = 目录分组树节点，无图标 = 真实工作区行」。两者都用同一套 hover 背景与 `⋯`/`＋` 操作，不加左侧高亮边、不加分割线。

## 3. 预期结果

```
yujinping.top                ← 合成目录（4 个工作区）
├── cdx
├── dsh-auth
├── agents-skills
└── md2x
codeup.aliyun.com            ← 合成目录（5 个工作区分支）
├── single-vue
├── apk                      ← 合成目录，2 个子分支
│   ├── single-kotlin
│   └── jiangsu_dx_yk_player
├── vorrel
└── nan-guang-work-report
```

- 只有 `yujinping.top` 与 `codeup.aliyun.com` 两棵顶级树。
- 未保存的当前目录 / 历史会话目录仍按既有方式显示，但不会因为成为其他工作区的共同祖先而被渲染成总根（它们不是已保存工作区，不能当合成的总根）。
- 只有一条工作区路径时保持原样，只有该工作区节点。

## 4. 其他用户 / 其他平台的预期

- **平铺型用户**（工作区是同一目录下的兄弟，如 `~/code/a`、`~/code/b`）：`~/code` 是合成总根，不显示，结果是 `a`、`b` 两行（与平铺一致）；若分支目录下再有多个工作区（如 `~/code/work/a`、`~/code/work/b`），则 `work` 作为一棵树保留。
- **服务器**（`/srv/team-a/app1`、`/srv/team-a/app2`、`/opt/tool`）：`/` 不显示，`team-a` 是树，`tool` 是一行；若 `/srv/team-a` 本身被保存为工作区，则它作为真实节点保留。
- **Windows**（`C:\repos\team-a\x`、`C:\repos\team-a\y`、`C:\repos\team-b\z`、`D:\work\w`）：不显示 `C:/`、`D:/`、`repos`；C 盘得到 `team-a` 树和 `z` 一行，D 盘得到 `w` 一行；两个盘不会拼出一棵假的总树。
- **UNC**（`\\server\share\team-a\x`、`...\team-a\y`、`...\team-b\z`）：`\\server\share` 不显示，`team-a` 是树，`z` 是一行。
- **只有一条工作区**：原样显示那一个节点，不产生合成目录。

## 5. 文件级改动

- `public/wstree.js`：`buildWorkspaceTree` 改为按卷建树（识别 POSIX `/`、Windows 盘符、UNC 共享根），压平单子节点合成目录，去掉合成总根并返回森林数组；Windows 路径分隔符 / 盘符 / 段比较归一。
- `public/wstree.test.mjs`：覆盖合成总根消失、单子目录包装层压平、分叉节点保留、真实祖先保留、单路径不变、多顶级树、多盘符、UNC、POSIX 散落路径。
- `public/app.js` / `public/style.css`：合成节点前加文件夹图标（`ws-folder`）；`baseName` 兼容 Windows 反斜杠。
- `public/wsrow-menu.test.mjs`：断言合成节点有文件夹图标、真实工作区行无图标。
- 本 spec。

## 6. 验收标准

1. 现有工作区渲染为上述两棵树，无 `workspace`、无 `nanguang-projects` 节点。
2. 合成目录仅在其下有 ≥ 2 个分支时出现；真实工作区节点永不隐藏。
3. 现有交互（折叠、置顶、菜单、新增会话、拖拽）不受影响。
4. `node --test public/*.test.mjs` 通过；重新构建安装后生效。

## 7. 验收记录（2026-12-15）

- `node --test public/*.test.mjs`：300 pass，0 fail。
- 实机 `workspaces.json` 校验：输出仅 `yujinping.top` 与 `codeup.aliyun.com` 两棵树，无 `workspace`、无 `nanguang-projects`；`apk` 作为双分支合成目录保留。
- `go vet ./...`、`go test ./...`、`go build -o cdx ./cmd/cdx` 通过；已安装 `/usr/local/bin/cdx`。
- 待人工：**手动重启 cdx** 后确认树节点文件夹图标与两棵树效果。
