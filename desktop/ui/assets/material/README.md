# Material Icon Theme assets (curated subset)

These files are derived from [`material-icon-theme@5.41.0`](https://github.com/material-extensions/vscode-material-icon-theme), licensed under the MIT License (see `LICENSE`).

- `material-icons.json` is the upstream file/folder mapping manifest.
- `icons/*.svg` contains a curated set of 223 common language, config, document, image, archive and folder icons.
- The manifest is included in full; mappings are emitted only when their target icon is in the 223-icon subset, otherwise the desktop falls back to Material's generic `file` / `folder` / `folder-open` icons. This keeps the universal app binary roughly 1.8 MB (1.79 MiB) larger instead of embedding all 1,261 icons (~11.8 MB larger).
- Upstream icons such as `kotlin`, `folder-css` and `folder-intellij` are excluded because Viva's SVG compiler does not currently support their gradient syntax.

## Regenerate

From `desktop/`:

```bash
go tool viva icons \
  -o ui/materialicons/icons.go \
  -pkg materialicons \
  -license ui/assets/material/LICENSE \
  ui/assets/material/icons

go run ./ui/materialicons/gen \
  -manifest ui/assets/material/material-icons.json \
  -icons-dir ui/assets/material/icons \
  -out ui/materialicons/mapping.go
```
