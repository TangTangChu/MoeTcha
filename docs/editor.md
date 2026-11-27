# 素材编辑器

`moetcha editor` 是一个只在本机监听的 Web 服务，用于编辑 `PACKS_DIR` 目录下的素材包。保存之前，编辑器会使用与线上服务相同的加载逻辑进行校验，因此通过校验的素材包可以直接由 `serve` 加载。

## 启动

```bash
moetcha editor                # 监听 127.0.0.1:8081
moetcha editor --open         # 启动后打开浏览器
moetcha editor --port 9001 --packs-dir ./data/packs
moetcha editor --port 0       # 由系统分配空闲端口
```

## 配置

| 配置 | 默认 | 说明 |
| --- | --- | --- |
| `PACKS_DIR` | `./data/packs` | 素材包根目录，由 `serve` 与 `editor` 共用。 |
| `EDITOR_HOST` | `127.0.0.1` | 编辑器监听的地址。 |
| `EDITOR_PORT` | `8081` | 编辑器监听的端口；值为 `0` 时由系统分配空闲端口。 |
| `EDITOR_TOKEN` | 空 | 访问令牌；监听非回环地址时必须设置。 |
| `EDITOR_MAX_UPLOAD_MB` | `32` | 单个上传文件的大小上限。 |

命令行参数 `--host`、`--port`、`--token`、`--packs-dir` 会覆盖对应的配置项。

## 访问控制

- 编辑器默认仅监听 `127.0.0.1`。若要监听其它地址，必须设置 `EDITOR_TOKEN`，否则服务拒绝启动。
- 设置令牌后，所有 `/api/*` 请求都必须携带 `X-Editor-Token`。校验通过时，服务会写入一个 `HttpOnly; SameSite=Strict` 的 cookie，因为浏览器加载图片时无法附加自定义请求头。
- 包 ID 与文件名按白名单校验：不允许路径分隔符、控制字符、Windows 保留名（CON、COM1 等）以及结尾的点和空格；解析后的路径必须位于 `PACKS_DIR` 之内。

## 与 serve 的配合

编辑器只修改磁盘上的 `meta.json` 与图片文件。正在运行的 `serve` 不会立即反映这些修改，需要在 `serve` 控制台执行 `reload`，或者重启服务。

工具栏提供两个校验入口：

- 「素材包检查」使用线上的加载器（`core.LoadPackFromDir` 与 `core.BuildIndexer`）加载当前素材包，并返回是否可加载、是否可生成题目，以及图片与标签的数量。
- 「题目预览」使用当前素材包的索引和线上的渲染管线生成一道题目，可以指定难度与标签，返回题面、图片与正确答案。

## 数据与操作

- 修改标签 key 时，编辑器会同步更新 Grid 标签、区域标签、相似引用、从属引用与维度分组归属，并在操作前显示受影响的引用数量。
- 「标签」页支持三类影响出题的标签配置：
  - **相似标签**：手工指定的相似标签，与维度分组自动推导的结果合并生效。
  - **从属标签（implies）**：命中本标签的 Grid 图视为同时具有这些标签，用于表达「双马尾 → 长发」这类包含关系；只作用于 Grid 图片，Click 区域不展开。
  - **维度分组（tag_groups）**：把标签按属性维度归组（如 发色 → [紫发, 金发]）。组内标签互为相似干扰源，hard 难度会优先选用同维度标签作为干扰图；`/challenge` 也可以用 `dimension` 参数把随机出题限定到该维度。一个标签只能归属一个维度。
- 裁剪从源图的取景原图裁出方形，写入目标文件。目标与源图为同一文件时原位重新取景；指定其它文件名时派生出新素材，源图保持不变，一张图可以派生多张子图。完整原图保存在 `<包>/.moetcha-editor/grid-originals/<stem>.webp`，重新取景与还原都以该文件为来源；原图缓存丢失时按当前图片自动重建，已保存的裁剪图不受影响。
- 删除素材包会连同整个目录一起删除，且无法恢复。
- 仍被 `meta.json` 引用的图片不能单独删除。
- `meta.json` 的字段包括 `pack_name`、`author`、`version`、`description`、`tag_defs`、`tag_groups`、`grid`、`click`、`grid_images`、`click_images` 与 `extra`；`extra` 及未知顶层字段在保存时原样保留。`tag_defs` 每项含 `name`（显示名）、`similar`（相似标签）与可选的 `implies`（从属标签）；`tag_groups` 为维度分组（组名 → 组内标签列表），留空时不写入。`grid_images` 与 `click_images` 的每个条目可含 `work` 字段（作品来源标注，可省略）；旧素材包没有该字段时视为未填，未填的图片保存时不写入 `work`。Grid 图片的 `work` 会作为伪标签参与出题：`/challenge` 随机选题、`/grid/generate` 与预览的 `tag` 参数都可以传作品名；在 `tag_defs` 中定义与作品同名的 key 可为作品配置显示名与相似作品（影响难度干扰选择），作品不会出现在悬空标签统计里。

## 排障

| 现象 | 处理 |
| --- | --- |
| 启动时提示令牌为空，且监听地址不是回环地址 | 设置 `EDITOR_TOKEN`，或者把 `EDITOR_HOST` 改回 `127.0.0.1`。 |
| 启动时提示端口被占用 | 用 `--port` 指定其它端口，或者用 `--port 0` 让系统分配。 |
| 启动时提示「编辑器前端未构建」 | 执行 `go generate ./editor/web`，再用 `-tags webassets` 重新编译。 |
| 在 serve 上看到的仍然是旧题目 | 在 `serve` 控制台执行 `reload`，或者重启服务。 |

## 接口

HTTP 接口参见 [API.md](../API.md) 的「素材编辑器」一节。
