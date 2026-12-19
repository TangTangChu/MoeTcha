# API

## 端口

8080

## 统一响应格式

所有 JSON 端点（`/challenge`、`/verify`、`/grid/generate`、`/asset` 的错误、`/healthz`、`/metrics`）都返回同一个信封：

```json
{
  "ok": true,
  "data": { ... },
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

失败时：

```json
{
  "ok": false,
  "error": {
    "code": "MACHINE_CODE",
    "message": "可读的中文信息"
  },
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

客户端只需判断 `ok`：`true` 读 `data`，`false` 读 `error`。`request_id` 与响应头 `X-Request-ID` 一致，便于排查。客户端可以自带 `X-Request-ID`，仅限字母、数字、短横线与下划线，最长 64 字符；不合规时服务端忽略并重新生成。

429 类响应（`RATE_LIMITED`、`TOO_MANY_ATTEMPTS`、`HIGH_FAIL_RATIO`）附带 `Retry-After` 头，单位为秒；对应限流窗口未配置时不带该头。

> `/asset/:key` 成功时返回图片二进制（非 JSON），只有失败时才走上面的错误信封。

## 跨域与安全

- **CORS**：默认开启（`CORS_ENABLED=true`），`CORS_ALLOWED_ORIGINS=*` 放行任意来源。生产环境请改为具体域名。预检 `OPTIONS` 直接返回 204。
- **安全响应头**：所有响应带 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`、`Cache-Control: no-store`。
- **内部错误不回显**：5xx 只返回 `{code:"INTERNAL", message:"内部错误"}`，细节进日志。

## GET /challenge

获取验证码题目。全部参数均为可选查询参数：

| 参数 | 说明 |
| --- | --- |
| `type` | `grid` / `click` / `random`，不传或传 `random` 时按其余参数约束下两侧素材的可用性随机选择题型 |
| `tag` | 单目标出题域：内容标签、作品名或角色名（作品与角色作为伪标签参与 Grid 出题） |
| `work` | 作品域出题，等价于 `tag=作品名`（仅 `type=grid` 支持） |
| `character` | 角色域出题，等价于 `tag=角色名`（仅 `type=grid` 支持） |
| `dimension` | 维度分组名（素材包 `tag_groups` 的组名），把随机出题的标签池限定到该维度；仅在未指定目标参数时可用 |
| `tags` | 多目标复合出题，逗号分隔，最多 4 个，目标同样可以是作品名或角色名 |
| `match` | `tags` 的匹配语义：`any`（默认）命中任一目标，`all` 需同时命中全部目标 |
| `negate` | 反向题：选出/点击**不**命中目标的部分 |
| `difficulty` | `easy` / `medium` / `hard`，按请求覆盖服务端难度（不影响安全策略） |

参数约束：`tag` / `work` / `character` / `tags` 四选一；`dimension` 不能与目标参数同用；`work`、`character` 以及 `match=all` 的多目标组合不支持 `type=click`；`negate` 必须与目标参数搭配使用。取值不合法或约束下没有可用素材时返回 400 `BAD_REQUEST`；涉及素材存在性的错误（标签、作品、角色、维度不存在等）只返回泛化提示，不回显具体名称，细节进服务端日志。

```bash
curl "http://localhost:8080/challenge"                             # 随机题型
curl "http://localhost:8080/challenge?type=grid&tag=紫发"           # 限定出题域（标签、作品名或角色名）
curl "http://localhost:8080/challenge?work=<作品名>"                # 作品域出题
curl "http://localhost:8080/challenge?character=<角色名>"           # 角色域出题
curl "http://localhost:8080/challenge?tags=紫发,碧瞳&match=all"      # 复合题「紫发且碧瞳」
curl "http://localhost:8080/challenge?tags=紫发,碧瞳"               # 复合题「紫发或碧瞳」
curl "http://localhost:8080/challenge?tag=金发&negate=true"         # 反向题「不是金发」
curl "http://localhost:8080/challenge?dimension=发色"               # 只从发色维度随机出题
```

题面文案：单目标题使用 pack 的 `question` 模板；复合题与否定题使用内置模板，例如「请选出所有『紫发』且『碧瞳』的图片」「请选出所有不是『金发』的图片」。否定 Grid 题的正确答案为全部不命中目标的图片，干扰项只从命中目标的图片中选取；否定 Click 题点击全部不命中的区域。

作品（Grid 图片的 `work`）与角色（`character`，每张图只有一个）作为伪标签参与 Grid 出题：随机出题的目标池与 `tag` / `work` / `character` / `tags` 都可以命中它们，题面沿用 pack 的 `question` 模板。同一作品下的角色互为相似目标，以角色出题时 hard 难度优先选同作品其它角色的图片作干扰项。

成功响应（`data` 内）：

```json
{
  "ok": true,
  "data": {
    "session_id": "2f0c8e1b9a9c4e1f1a3b2c4d5e6f7788",
    "type": "grid",
    "question": "请选择所有包含【猫】的图片",
    "expires_at": "2026-08-01T12:02:00Z",
    "grid": {
      "images": [
        {"image_id": "e3b0c44298fc1c14", "asset_key": "a1b2c3d4"}
      ]
    },
    "token": "<signed-token>"
  },
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

`expires_at` 是会话过期时间（RFC3339），客户端可据此做倒计时或自动刷新。

Click 题：

```json
{
  "ok": true,
  "data": {
    "session_id": "2f0c8e1b9a9c4e1f1a3b2c4d5e6f7788",
    "type": "click",
    "question": "请点击所有包含【猫】的区域",
    "expires_at": "2026-08-01T12:02:00Z",
    "click": {
      "image": {"image_id": "e3b0c44298fc1c14", "asset_key": "a1b2c3d4"},
      "required": 2
    }
  },
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

> `grid.images[].image_id` 与 `click.image.image_id` 是本次会话内的不透明随机令牌（16 位十六进制，每次请求重新生成），不代表源文件名与素材包结构；客户端原样回传给 `/verify` 即可，不要猜测或构造。管理端点 `/grid/generate` 才返回真实 ID。
> `token` 仅当配置 `CAPTCHA_TOKEN_ENABLED=true`（启用 Token 签名与绑定）时返回，默认关闭时该字段不出现。

## POST /verify

提交答案校验。**无论答对答错都返回 HTTP 200**，客户端读 `data.solved` 判断，不要靠 HTTP 状态码。只有请求级失败（会话过期、限流、绑定校验不过等）才返回 4xx。

请求体：`session_id`、`token` 以及 `grid` 或 `click` 对象。`grid` 提交 `image_ids` 数组，`click` 提交 `points` 数组（含 `x`、`y`）。挑战类型由服务端按 session 判定，请求体不需要也不读取 `type` 字段；同时携带 `grid` 与 `click` 时，只读取与会话类型匹配的那个，另一个忽略。请求体上限 1MB，超出返回 413 `PAYLOAD_TOO_LARGE`。

```bash
curl -X POST "http://localhost:8080/verify" -H "Content-Type: application/json" \
  -d '{"session_id":"...","token":"<signed-token>","grid":{"image_ids":["e3b0c44298fc1c14"]}}'
```

答对：

```json
{
  "ok": true,
  "data": {"solved": true, "correct": 2, "total": 2},
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

答错（仍是 200，`data.solved=false`，`data.code` 给出原因；**不返回 `correct`/`total`**，避免泄露选对数量被消除法逐张替换破解）：

```json
{
  "ok": true,
  "data": {"solved": false, "code": "WRONG_COUNT", "reason": "数量不匹配"},
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

`correct`/`total` 仅在 `solved=true` 时返回。点击题越界点不在响应里回显坐标，只进服务端日志。

会话过期等请求级失败（4xx）：

```json
{
  "ok": false,
  "error": {"code": "SESSION_EXPIRED", "message": "会话不存在或已过期"},
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

Click 挑战：题目返回的 `click.required` 表示需点击的目标数量，`question` 用 `{count}` 占位符提示（`required>0` 显示具体数量，否则显示「所有」）。点击数必须正好等于 `required`，每个点需落在不同目标区域内。点击坐标 `x`/`y` 以返回图片为基准，是原点在左上角的像素坐标。响应里的 `required` 始终是具体正数；「0 表示全部」仅是服务端对未配置场景的内部回退，客户端不会收到 0。难度（`CAPTCHA_DIFFICULTY`）对 grid 调节干扰图相似度；对 click，pack 未显式配置 `count` 时 easy 会减少需点击数量并在题面揭示具体数量，medium/hard 维持点击全部（click 的难度维度弱于 grid，hard 与 medium 均为「点全部」）。

每个会话最多可验证 `CAPTCHA_MAX_ATTEMPTS` 次（默认 3），答对后会话立即销毁，答错可留在会话内重试。尝试次数用尽后会话失效，再次提交返回 410 `SESSION_EXPIRED`，与过期的表现一致，此时应重新拉取题目。

## GET /asset/:key

按 `asset_key` 获取图片内容。成功返回二进制，内容类型按实际编码判断。

```bash
curl "http://localhost:8080/asset/a1b2c3d4" --output image.webp
```

失败返回统一错误信封（如 404 `NOT_FOUND`）。

临时资产采用 TTL 生命周期：

- 生成后 `expires_at` 之前可**反复访问**，访问次数不限；访问本身不会触发删除。
- 过期后第一次访问返回 404 `NOT_FOUND`，与 key 不存在的表现一致（客户端无需区分）。
- 默认 TTL 为 `CAPTCHA_TTL`（默认 2 分钟）；`/grid/generate` 的 `temporary_ttl_seconds` 可覆盖，最长 86400 秒。

> `/asset/:key` **无需鉴权**：TTL 窗口内拿到 URL 即可访问图片。若生成内容敏感，应在网关或鉴权层限制访问，或缩短 TTL。

## POST /grid/generate

从已加载 Grid 素材合成一张带编号的网格图，写入临时 asset。

鉴权：配置了 `API_TOKENS` 时需 `Authorization: Bearer <token>` 或 `X-API-Token: <token>`；未配置时开放（仅适合内网/本地开发）。

最小请求体：

```json
{"tag": "猫", "image_count": 9, "correct_count": 3}
```

常用参数：

- `tag`：单目标，可为内容标签、作品名或角色名（后两者经伪标签命中），与 `tags` 二选一；不传目标参数时随机选一个目标，作品名与角色名也在随机池内。
- `tags` + `match`：多目标复合出题，语义与 `/challenge` 一致（`any` 默认，`all` 需全部命中）。
- `negate`：反向合成，不命中目标的图片为正确图片，命中目标的图片充当干扰项；必须与目标参数搭配。
- `dimension`：维度分组名，把随机目标的池限定到该维度；不能与 `tag` / `tags` 同用。
- `image_count` 或 `size`：图片数量，默认用 pack 配置。
- `correct_count`：正确图片数量；不传用 `correct_min/correct_max` 随机。
- `image_ids`：可选，显式指定全部图片 ID（`pack_id:image_id` 或裸 ID）。
- `correct_image_ids`：可选，显式指定正确图片，须为 `image_ids` 子集。
- `correct_numbers`：可选，配合 `image_ids`，按顺序指定 1-based 正确编号。
- `distractor_image_ids`：可选，固定部分干扰图，其余按 `difficulty` 补齐。
- `exclude_image_ids`：可选，随机选图时排除的图片 ID；显式选图时忽略。
- `rows`、`columns`（或 `cols`）：布局行列；不传自动选接近正方形的布局。
- `tile_width`、`tile_height`、`gap`、`padding`：尺寸参数，默认 tile `160x160`。
- `tile_radius`：图块圆角半径，默认 0；上限 256，且不超过图块短边的一半。
- `fit`：`cover`/`contain`/`stretch`，默认 `cover`。
- `show_labels`、`label_scale`、`label_position`：编号绘制，编号从 1 开始。
- `background`、`label_color`、`label_background`：支持 `#RGB`/`#RGBA`/`#RRGGBB`/`#RRGGBBAA` 及少量颜色名。
- `format`：`webp`（默认）/ `png` / `jpeg`，`content_type` 随之变化；JPEG 不支持透明，透明背景会合成到白底。
- `shuffle`：合成前是否打乱，默认 `true`；显式编号场景通常设 `false`。
- `quality`：WebP / JPEG 质量 1~100，默认 80；PNG 忽略。
- `difficulty`：`easy`/`medium`/`hard`。
- `seed`：随机种子，便于复现。
- `apply_renderer`：是否应用渲染/干扰管线，默认 `true`。
- `temporary_ttl_seconds`：临时 asset 生命周期（秒），0 用默认 TTL（`CAPTCHA_TTL`），最大 86400；过期语义见「GET /asset/:key」一节。

成功响应（`data` 内，`correct_numbers` 与每个 tile 的 `number` 均为 1-based；`match` 仅在多目标时返回）：

```json
{
  "ok": true,
  "data": {
    "id": "f4d1...",
    "asset_key": "a1b2c3d4",
    "asset_url": "http://localhost:8080/asset/a1b2c3d4",
    "content_type": "image/webp",
    "expires_at": "2026-07-28T12:00:00Z",
    "tag": "猫",
    "tag_display": "猫",
    "tags": ["猫"],
    "negate": false,
    "question": "请选出所有「猫」",
    "image_count": 4,
    "correct_count": 2,
    "correct_numbers": [1, 3],
    "correct_image_ids": ["animals:cat_01", "animals:cat_02"],
    "width": 376, "height": 376,
    "rows": 2, "columns": 2,
    "tile_width": 180, "tile_height": 180, "tile_radius": 0, "gap": 8, "padding": 8,
    "format": "webp",
    "tiles": [
      {"number": 1, "image_id": "animals:cat_01", "file": "cat_01.webp", "work": "喵之家", "character": "小喵", "tags": ["猫"], "correct": true, "x": 8, "y": 8, "width": 180, "height": 180}
    ]
  },
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

> 该接口返回答案元数据，适合编辑器/内部工具。暴露给最终验证码客户端时应在网关或鉴权层限制访问。
> 注意：此处的 `image_id` / `correct_image_ids` 是真实的 `PackID:文件名`（供编辑器引用素材），与 `/challenge` 的不透明令牌不同。请求体上限 1MB，超出返回 413 `PAYLOAD_TOO_LARGE`。

## GET /metrics

返回累计计数快照（`data` 内）。鉴权同 `/grid/generate`：配置了 `API_TOKENS` 时需 `Authorization: Bearer <token>` 或 `X-API-Token: <token>`；未配置时开放。

```json
{
  "ok": true,
  "data": {
    "challenges_generated": 12,
    "challenges_grid": 9,
    "challenges_click": 3,
    "grid_images_generated": 3,
    "verifications_ok": 8,
    "verifications_fail": 2,
    "assets_served": 20,
    "active_sessions": 2
  },
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

计数器是进程生命周期内的累计值，重启清零。`active_sessions` 为当前存活的验证码会话数。

## /healthz

健康检查，允许任何 HTTP 方法。

```bash
curl -X POST "http://localhost:8080/healthz"
```

```json
{
  "ok": true,
  "data": {"status": 200, "text": "Ciallo～(∠・ω< )⌒★", "method": "POST"},
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

## 素材编辑器

`moetcha editor` 通过独立端口监听（默认 `http://127.0.0.1:8081`），与验证码服务运行在不同进程中。`serve` 不提供这些路由，访问时返回 404。

- 响应格式与验证码接口相同（统一信封）。
- 设置 `EDITOR_TOKEN` 后，`/api/*` 请求必须携带 `X-Editor-Token`。校验通过时，服务会写入一个 `HttpOnly; SameSite=Strict` 的会话 cookie，供加载图片等无法附加请求头的请求使用。
- 请求体上限：meta 8 MB；单张图片 `EDITOR_MAX_UPLOAD_MB`（默认 32 MB）。
- 文件名通过 query 参数（`?name=`）传递。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/overview` | 版本、`packs_dir`、包数、是否要求令牌、上传上限、难度 |
| GET | `/api/packs` | 包列表（图片数、标签数、悬空标签、结构问题数、更新时间） |
| POST | `/api/packs` | `{"id":"demo"}` 新建，写入合法的空 `meta.json` |
| DELETE | `/api/packs/:id` | 删除整个素材包目录 |
| GET | `/api/packs/:id` | `meta` + 文件清单 + 校验问题 |
| PUT | `/api/packs/:id/meta` | 保存整份 meta（先校验，失败 422） |
| POST | `/api/packs/:id/validate` | 只校验，不写入文件 |
| POST | `/api/packs/:id/inspect` | 素材包检查：用线上加载器加载并建立索引 |
| POST | `/api/packs/:id/preview` | 真实出一题并返回答案。请求体：`kind`（`grid`/`click`/`random`，省略为 `random`）、`difficulty`（`easy`/`medium`/`hard`，省略用服务配置）以及与 `/challenge` 同义的目标字段 `tag` / `work` / `character` / `tags` / `match` / `negate` / `dimension`（`tags` 为数组）；约束不满足返回 400 `BAD_REQUEST`。`random` 按标签实际归属随机选题型；返回体含题面、目标 `tag` 与每个图块的源图文件名 `file` |
| GET | `/api/preview/asset/:key` | 预览图（内存资产，TTL 同 `CAPTCHA_TTL`） |
| POST | `/api/packs/:id/compose` | 请求体与 `/grid/generate` 相同（上限 1MB），用线上渲染管线合成一张网格图；`asset_url` 指向 `/api/preview/asset/:key`，返回体另含 `tags`、`match`、`negate`、`tile_radius`、`format` 与每个 tile 的 `work` / `character`。参数错误返回 400 `BAD_REQUEST`，素材不足返回 409 `PREVIEW_UNAVAILABLE` |
| POST | `/api/packs/:id/images` | multipart 单文件上传，转 WebP（保留尺寸） |
| GET | `/api/packs/:id/file?name=&w=&v=` | 取图；`w` 存在时返回缩略图 |
| GET | `/api/packs/:id/original?name=` | 取景原图（缺失时自动由当前图片生成） |
| GET | `/api/packs/:id/crop` | `?name=` 返回上次裁剪区域 `{"x","y","size"}`，没有记录时为 `null` |
| POST | `/api/packs/:id/crop` | `{"source","name","x","y","size"}` 从 source 的取景原图裁方形写入 name；name 与 source 相同时原位重新取景，否则派生新文件（已存在则覆盖） |
| POST | `/api/packs/:id/crop/reset` | `{"name"}` 用原图还原 |
| DELETE | `/api/packs/:id/file?name=` | 删文件；仍被 meta 引用时 409 |

校验失败示例（HTTP 422，`details` 逐条给出可定位的问题）：

```json
{
  "ok": false,
  "error": {
    "code": "VALIDATION_FAILED",
    "message": "素材包校验不通过（2 个问题）：Grid 图片「a.webp」至少需要一个标签",
    "details": [
      {"scope": "grid_images[0]", "code": "IMAGE_TAGS_EMPTY", "message": "…", "target": {"kind": "grid", "file": "a.webp", "index": 0}}
    ]
  },
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

编辑器错误码：

| code | HTTP | 含义 |
| --- | --- | --- |
| `PACK_NOT_FOUND` | 404 | 素材包不存在 |
| `PACK_EXISTS` | 409 | 同名素材包已存在 |
| `VALIDATION_FAILED` | 422 | 校验不通过，`details` 带问题列表 |
| `BAD_PATH` | 400 | 包 ID / 文件名非法（路径穿越、保留名、非法字符） |
| `FILE_IN_USE` | 409 | 文件仍被 meta 引用 |
| `UNSUPPORTED_MEDIA` | 415 | 不是受支持的图片 |
| `IMAGE_DECODE_FAILED` | 422 | 图片无法解码 |
| `INVALID_CROP` | 400 | 裁剪矩形越界或尺寸非法 |
| `BAD_REQUEST` | 400 | 预览的目标约束或合成的请求参数不合法 |
| `PREVIEW_UNAVAILABLE` | 409 | 当前素材不足以生成题目 |
| `UNAUTHORIZED` | 401 | 缺少或错误的编辑器令牌 |

## 错误码

所有 4xx/5xx 响应都走统一信封的 `error`。`code` 供程序化处理/i18n，`message` 供人阅读。

通用：

| code | HTTP | 含义 |
|---|---|---|
| `BAD_REQUEST` | 400 | 请求参数不合法 |
| `UNAUTHORIZED` | 401 | 缺少或无效 API Token |
| `FORBIDDEN` | 403 | IP/UA 绑定校验不过 |
| `NOT_FOUND` | 404 | 资源不存在（含未知路由） |
| `METHOD_NOT_ALLOWED` | 405 | 不支持的请求方法 |
| `RATE_LIMITED` | 429 | 触发限流 |
| `PAYLOAD_TOO_LARGE` | 413 | 请求体超限（上限 1MB） |
| `INTERNAL` | 500 | 内部错误（不回显细节） |
| `SERVICE_UNINITIALIZED` | 500 | 服务组件未初始化 |

`/verify` 请求级失败码：

| code | HTTP | 含义 |
|---|---|---|
| `EMPTY_SESSION` | 400 | session_id 为空 |
| `SESSION_EXPIRED` | 410 | 会话不存在、已过期或尝试次数用尽 |
| `TOO_FAST` | 400 | 验证过快 |
| `MISSING_UA` | 403 | 缺少 User-Agent |
| `UA_MISMATCH` | 403 | User-Agent 不匹配 |
| `IP_MISMATCH` | 403 | IP 不匹配 |
| `TOO_MANY_ATTEMPTS` | 429 | IP 尝试次数过多 |
| `HIGH_FAIL_RATIO` | 429 | 失败率过高 |
| `TOKEN_INVALID` | 401 | Token 无效或已过期 |
| `MISSING_GRID` | 400 | 缺少 grid 请求体 |
| `MISSING_CLICK` | 400 | 缺少 click 请求体 |
| `CHALLENGE_MISSING` | 400 | challenge 数据缺失 |
| `UNKNOWN_TYPE` | 400 | 未知 challenge 类型 |

`/verify` 验证结果码（`data.solved=false` 时 `data.code`，HTTP 始终 200）：

| code | 含义 |
|---|---|
| `TYPE_MISMATCH` | challenge 类型不匹配 |
| `NO_SELECTION` | 未选择图片 |
| `EMPTY_IMAGE_ID` | 存在空图片 ID |
| `WRONG_COUNT` | 数量不匹配 |
| `WRONG_SELECTION` | 包含错误选项 |
| `NO_REGIONS` | 挑战缺少区域 |
| `NO_POINTS` | 未提供点击点 |
| `POINT_OUT_OF_REGION` | 点击点不在目标区域 |
| `WRONG_CLICK_COUNT` | 点击数量不匹配 |
| `DUPLICATE_REGION` | 重复点击同一区域 |
