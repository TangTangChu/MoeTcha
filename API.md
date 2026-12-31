<!-- 由 go generate ./transport/http 自动生成，请勿直接编辑。 -->

# MoeTcha API

[验证码服务](#验证码服务) · [素材编辑器](#素材编辑器) · [错误码](#错误码) · [数据模型](#数据模型) · [OpenAPI JSON](docs/openapi.json)

## 通用约定

收到 JSON 响应后，先检查 `ok`。若为 `true`，从 `data` 读取结果。若为 `false`，`error.code` 给出错误码，`error.message` 说明原因。时间均采用 RFC 3339 格式。

图片下载成功时，响应体是二进制数据。

客户端可在请求头中设置 `X-Request-ID`，长度为 1–64 个字符，只允许英文字母、数字、短横线和下划线。若省略或格式不符，服务端会生成新标识。响应头中的值与 JSON 的 `request_id` 一致。

收到 HTTP 429 时，可根据 `Retry-After` 判断应等待多少秒再试。未配置相应的限流窗口时，响应中没有该字段。

验证码服务和素材编辑器都会设置响应头 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY` 和 `Referrer-Policy: no-referrer`。验证码服务还会设置 `Cache-Control: no-store`。

`moetcha serve` 默认启用 CORS，允许任意来源，并以 HTTP 204 响应预检请求。生产环境请用 `CORS_ALLOWED_ORIGINS` 指定允许的来源。

## 验证码服务

启动 `moetcha serve` 后，默认可通过 `http://localhost:8080` 访问。

设置 `API_TOKENS` 后，调用网格合成或指标查询接口时，需在请求头中提供 `Authorization: Bearer <token>` 或 `X-API-Token: <token>`。若两者同时存在，服务端优先读取 `X-API-Token`。未设置 `API_TOKENS` 时，这两个接口无须鉴权。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/challenge` | [获取验证码](#get_challenge) |
| POST | `/verify` | [提交答案](#post_verify) |
| GET | `/asset/{key}` | [读取临时图片](#get_asset_key) |
| POST | `/grid/generate` | [合成带编号的网格图](#post_grid_generate) |
| GET | `/metrics` | [查看运行指标](#get_metrics) |
| 多种 | `/healthz` | [健康检查](#get_healthz) |

<a id="get_challenge"></a>

### 获取验证码

**GET** `/challenge`

`tag`、`work`、`character` 和 `tags` 最多选一项。若不指定目标，可用 `dimension` 限定随机出题的范围。参数组合无效或没有符合条件的素材时，服务端返回 HTTP 400。

**网格题（Grid）** 可按标签、作品名或角色名出题。难度越高，系统越倾向于用相似的图片作干扰项，例如同一作品中的其他角色。

**点击题（Click）** 不支持 `work`、`character`，也不能要求一个区域同时匹配多个标签（`match=all`）。素材包未设置 `count` 时，`easy` 可能减少所需的点击次数，`medium` 和 `hard` 则要求点选全部符合条件的区域。

复合题和反向题使用内置模板。其他题目按素材包中的 `question` 生成题面。

根据 `data.type` 读取 `data.grid` 或 `data.click`，用 `asset_key` 下载图片。`image_id` 是 16 位十六进制随机标识，仅在本次会话内有效。回答网格题时，请原样传回所选图片的 ID。

`expires_at` 表示过期时间，采用 RFC 3339 格式。仅当 `CAPTCHA_TOKEN_ENABLED=true` 时，响应中才可能包含 `token`。

```bash
curl "http://localhost:8080/challenge"
curl -G "http://localhost:8080/challenge" --data-urlencode "type=grid" --data-urlencode "tag=紫发"
curl -G "http://localhost:8080/challenge" --data-urlencode "tags=紫发,碧瞳" -d "match=all"
curl -G "http://localhost:8080/challenge" --data-urlencode "tag=金发" -d "negate=true"
curl -G "http://localhost:8080/challenge" --data-urlencode "dimension=发色"
```

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `character` | query | string | 否 | 按角色出题，仅限 Grid |
| `difficulty` | query | `easy` / `medium` / `hard` | 否 | 仅对本次出题生效，省略时沿用服务端配置 |
| `dimension` | query | string | 否 | 从 tag_groups 中指定的分组随机选择目标，不能同时指定具体标签、作品或角色 |
| `match` | query | `any` / `all` | 否 | 与 tags 一起使用。any 表示匹配任意一项（默认），all 表示必须全部匹配 |
| `negate` | query | boolean | 否 | 设为 true 时出反向题，要求选出或点击不符合条件的部分。须先指定目标 |
| `tag` | query | string | 否 | 单个标签、作品名或角色名 |
| `tags` | query | string | 否 | 用英文逗号分隔多个目标，去重后最多 4 个 |
| `type` | query | `grid` / `click` / `random` | 否 | 默认为 random，服务端根据可用素材随机选择题型 |
| `work` | query | string | 否 | 按作品出题，仅限 Grid |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [ChallengeResponse](#challengeresponse) |
| 400 | BAD_REQUEST |
| 429 | RATE_LIMITED |
| 500 | SERVICE_UNINITIALIZED / INTERNAL |

**HTTP 200 响应示例 · 点击题**

```json
{
  "data": {
    "click": {
      "image": {
        "asset_key": "a1b2c3d4",
        "image_id": "e3b0c44298fc1c14"
      },
      "required": 2
    },
    "expires_at": "2026-08-01T12:02:00Z",
    "question": "请点击图中 2 个「猫」",
    "session_id": "2f0c8e1b9a9c4e1f1a3b2c4d5e6f7788",
    "type": "click"
  },
  "ok": true,
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

**HTTP 200 响应示例 · 网格题**

```json
{
  "data": {
    "expires_at": "2026-08-01T12:02:00Z",
    "grid": {
      "images": [
        {
          "asset_key": "a1b2c3d4",
          "image_id": "e3b0c44298fc1c14"
        },
        {
          "asset_key": "b2c3d4e5",
          "image_id": "51df028fa67e2d0a"
        }
      ]
    },
    "question": "请选择所有包含【猫】的图片",
    "session_id": "2f0c8e1b9a9c4e1f1a3b2c4d5e6f7788",
    "token": "signed-token",
    "type": "grid"
  },
  "ok": true,
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

<a id="post_verify"></a>

### 提交答案

**POST** `/verify`

请求体最多 1 MiB。网格题的答案填在 `grid.image_ids` 中，点击题的坐标填在 `click.points` 中。无须指定 `type`。如果同时提供两项，服务端只读取与当前题型对应的字段。

坐标以题图左上角为原点，单位为像素。请按 `click.required` 指定的次数点击，每次选中一个不同的目标区域。

**无论答对还是答错，服务端都返回 HTTP 200。** 请查看 `data.solved` 判断结果。

- `true` 表示验证通过。响应包含 `data.correct` 和 `data.total`，本次会话随即结束。
- `false` 表示答案有误。`data.code` 和 `data.reason` 说明原因。服务端不会透露答对了几项或共有几项。

答错后可在同一会话中重试。`CAPTCHA_MAX_ATTEMPTS` 指定验证上限，默认为 3 次。若会话已过期或已达上限，再次提交时服务端会返回 HTTP 410。此时请重新获取验证码。

```bash
curl "http://localhost:8080/verify" -H "Content-Type: application/json" -d '{"session_id":"...","grid":{"image_ids":["e3b0c44298fc1c14"]}}'
```

请求体格式为 `application/json`，参数见 [verifyRequest](#verifyrequest)。

**请求示例 · 点击题**

```json
{
  "click": {
    "points": [
      {
        "x": 42,
        "y": 73
      },
      {
        "x": 180,
        "y": 65
      }
    ]
  },
  "session_id": "2f0c8e1b9a9c4e1f1a3b2c4d5e6f7788"
}
```

**请求示例 · 网格题**

```json
{
  "grid": {
    "image_ids": [
      "e3b0c44298fc1c14"
    ]
  },
  "session_id": "2f0c8e1b9a9c4e1f1a3b2c4d5e6f7788",
  "token": "signed-token"
}
```

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [VerifyResult](#verifyresult) |
| 400 | BAD_REQUEST / EMPTY_SESSION / TOO_FAST / MISSING_GRID / MISSING_CLICK / CHALLENGE_MISSING / UNKNOWN_TYPE |
| 401 | TOKEN_INVALID |
| 403 | MISSING_UA / UA_MISMATCH / IP_MISMATCH |
| 410 | SESSION_EXPIRED |
| 413 | PAYLOAD_TOO_LARGE |
| 429 | TOO_MANY_ATTEMPTS / HIGH_FAIL_RATIO / RATE_LIMITED |
| 500 | INTERNAL |

**HTTP 200 响应示例 · 答对**

```json
{
  "data": {
    "correct": 1,
    "solved": true,
    "total": 1
  },
  "ok": true,
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

**HTTP 200 响应示例 · 答错**

```json
{
  "data": {
    "code": "WRONG_COUNT",
    "reason": "数量不匹配",
    "solved": false
  },
  "ok": true,
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

<a id="get_asset_key"></a>

### 读取临时图片

**GET** `/asset/{key}`

将路径中的 `{key}` 替换为 `asset_key`。此接口无须鉴权，任何持有链接的人都能在有效期内多次下载图片。

`CAPTCHA_TTL` 指定图片的有效期，默认为 2 分钟。资源过期或不存在时，服务端均返回 HTTP 404。

```bash
curl "http://localhost:8080/asset/a1b2c3d4" --output image.webp
```

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `key` | path | string | 是 | 出题或合成时返回的 `asset_key` |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | 图片数据（image/jpeg、image/png、image/webp） |
| 404 | NOT_FOUND |
| 500 | SERVICE_UNINITIALIZED |

<a id="post_grid_generate"></a>

### 合成带编号的网格图

**POST** `/grid/generate` · 配置 `API_TOKENS` 后需鉴权

请求体最多 1 MiB。发送空对象 `{}` 可让服务端随机选图。合成后，用 `asset_url` 下载网格图。`correct_numbers` 和 `tiles[].number` 均从 1 开始编号。只有指定多个目标时，响应才包含 `match`。

此接口适合内部工具使用。响应中含有正确答案和真实素材 ID。后者由包 ID和去掉扩展名的文件名组成，例如 `animals:cat` 对应素材包 `animals` 中的 `cat.webp`。请限制访问，避免向验证码客户端泄露答案。

请求体格式为 `application/json`，参数见 [GridImageGenerateRequest](#gridimagegeneraterequest)。

**请求示例**

```json
{
  "columns": 2,
  "correct_count": 1,
  "image_count": 2,
  "tag": "猫"
}
```

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [GridImageGenerateResult](#gridimagegenerateresult) |
| 400 | BAD_REQUEST |
| 401 | UNAUTHORIZED |
| 413 | PAYLOAD_TOO_LARGE |
| 429 | RATE_LIMITED |
| 500 | INTERNAL / SERVICE_UNINITIALIZED |

**HTTP 200 响应示例**

```json
{
  "data": {
    "apply_renderer": true,
    "asset_key": "a1b2c3d4",
    "asset_url": "http://localhost:8080/asset/a1b2c3d4",
    "background": "#f2f2f2ff",
    "columns": 2,
    "content_type": "image/webp",
    "correct_count": 1,
    "correct_image_ids": [
      "animals:cat"
    ],
    "correct_numbers": [
      1
    ],
    "created_at": "2026-08-01T12:00:00Z",
    "difficulty": "easy",
    "expires_at": "2026-08-01T12:02:00Z",
    "fit": "cover",
    "format": "webp",
    "gap": 0,
    "height": 160,
    "id": "faed8f3c4d1245aea1f846f190a7a13f",
    "image_count": 2,
    "label_background": "#000000be",
    "label_color": "#ffffffff",
    "label_position": "top_left",
    "label_scale": 3,
    "negate": false,
    "padding": 0,
    "quality": 80,
    "question": "请选出所有「猫」",
    "rows": 1,
    "seed": 9,
    "show_labels": true,
    "shuffle": true,
    "tag": "猫",
    "tag_display": "猫",
    "tags": [
      "猫"
    ],
    "tile_height": 160,
    "tile_radius": 0,
    "tile_width": 160,
    "tiles": [
      {
        "character": "小喵",
        "correct": true,
        "file": "cat.webp",
        "height": 160,
        "image_id": "animals:cat",
        "number": 1,
        "tags": [
          "猫"
        ],
        "width": 160,
        "work": "喵之家",
        "x": 0,
        "y": 0
      },
      {
        "correct": false,
        "file": "dog.webp",
        "height": 160,
        "image_id": "animals:dog",
        "number": 2,
        "tags": [
          "狗"
        ],
        "width": 160,
        "x": 160,
        "y": 0
      }
    ],
    "width": 320
  },
  "ok": true,
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

<a id="get_metrics"></a>

### 查看运行指标

**GET** `/metrics` · 配置 `API_TOKENS` 后需鉴权

计数器记录进程启动以来的累计值，重启后清零。若存储后端支持会话统计，`active_sessions` 显示当前活跃会话数。

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [Metrics](#metrics) |
| 401 | UNAUTHORIZED |

**HTTP 200 响应示例**

```json
{
  "data": {
    "assets_served": 0,
    "challenges_click": 0,
    "challenges_generated": 0,
    "challenges_grid": 0,
    "grid_images_generated": 0,
    "verifications_fail": 0,
    "verifications_ok": 0
  },
  "ok": true,
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

<a id="get_healthz"></a>

### 健康检查

**GET / POST / PUT / PATCH / HEAD / OPTIONS / DELETE / CONNECT / TRACE** `/healthz`

`data.method` 显示本次请求使用的 HTTP 方法。`HEAD` 仅返回响应头。启用 CORS 后，`OPTIONS` 的状态码为 204。

OpenAPI 3.0 未定义 `CONNECT`，因此规范文件用扩展字段 `x-connect` 记录它。

```bash
curl -X POST "http://localhost:8080/healthz"
```

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [healthResult](#healthresult) |

**HTTP 200 响应示例**

```json
{
  "data": {
    "method": "GET",
    "status": 200,
    "text": "Ciallo～(∠・ω< )⌒★"
  },
  "ok": true,
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

## 素材编辑器

以下接口由独立运行的 `moetcha editor` 提供，默认地址为 `http://127.0.0.1:8081`。

设置 `EDITOR_TOKEN` 后，每次请求都需要有效凭据。首次调用时请在 `X-Editor-Token` 请求头中提供令牌。校验通过后，编辑器会写入名为 `moetcha_editor_token` 的 Cookie，有效期为 12 小时，属性为 `HttpOnly` 和 `SameSite=Strict`。此后浏览器加载图片等资源时可直接使用该 Cookie。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | `/api/overview` | [查看编辑器概况](#get_api_overview) |
| GET | `/api/packs` | [列出素材包](#get_api_packs) |
| POST | `/api/packs` | [新建素材包](#post_api_packs) |
| GET | `/api/packs/{id}` | [读取素材包](#get_api_packs_id) |
| DELETE | `/api/packs/{id}` | [删除素材包](#delete_api_packs_id) |
| PUT | `/api/packs/{id}/meta` | [保存素材包元数据](#put_api_packs_id_meta) |
| POST | `/api/packs/{id}/validate` | [校验素材包](#post_api_packs_id_validate) |
| POST | `/api/packs/{id}/inspect` | [检查素材包能否加载](#post_api_packs_id_inspect) |
| POST | `/api/packs/{id}/preview` | [预览题目和答案](#post_api_packs_id_preview) |
| POST | `/api/packs/{id}/compose` | [在指定素材包中合成网格图](#post_api_packs_id_compose) |
| GET | `/api/preview/asset/{key}` | [读取预览图](#get_api_preview_asset_key) |
| POST | `/api/packs/{id}/images` | [上传单张图片](#post_api_packs_id_images) |
| GET | `/api/packs/{id}/file` | [读取图片或缩略图](#get_api_packs_id_file) |
| GET | `/api/packs/{id}/original` | [读取取景原图](#get_api_packs_id_original) |
| GET | `/api/packs/{id}/crop` | [读取上次裁剪范围](#get_api_packs_id_crop) |
| POST | `/api/packs/{id}/crop` | [裁剪图片](#post_api_packs_id_crop) |
| POST | `/api/packs/{id}/crop/reset` | [还原裁剪](#post_api_packs_id_crop_reset) |
| DELETE | `/api/packs/{id}/file` | [删除图片](#delete_api_packs_id_file) |

<a id="get_api_overview"></a>

### 查看编辑器概况

**GET** `/api/overview`

查看版本、素材包目录及数量、单个文件的上传上限和默认难度。`token_required` 表示是否需要令牌，`preview` 表示能否预览。

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [overviewResult](#overviewresult) |
| 401 | UNAUTHORIZED |
| 500 | INTERNAL |

<a id="get_api_packs"></a>

### 列出素材包

**GET** `/api/packs`

列表按 ID 排序。每项列出图片、标签、悬空标签和校验问题的数量，以及最近更新时间。

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [packListResult](#packlistresult) |
| 401 | UNAUTHORIZED |
| 500 | INTERNAL |

<a id="post_api_packs"></a>

### 新建素材包

**POST** `/api/packs`

编辑器以 `id` 为目录名创建空素材包，并将默认配置写入 `meta.json`。

请求体格式为 `application/json`，参数见 [createPackRequest](#createpackrequest)。

**请求示例**

```json
{
  "id": "demo"
}
```

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 201 | `data` 为 [PackData](#packdata) |
| 400 | BAD_REQUEST / BAD_PATH |
| 401 | UNAUTHORIZED |
| 409 | PACK_EXISTS |
| 500 | INTERNAL |

<a id="get_api_packs_id"></a>

### 读取素材包

**GET** `/api/packs/{id}`

返回元数据、文件清单和校验问题。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [PackData](#packdata) |
| 400 | BAD_PATH |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 500 | INTERNAL |

<a id="delete_api_packs_id"></a>

### 删除素材包

**DELETE** `/api/packs/{id}`

编辑器会删除整个目录及其中的所有文件。此操作无法撤销。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [deleteResult](#deleteresult) |
| 400 | BAD_PATH |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 500 | INTERNAL |

<a id="put_api_packs_id_meta"></a>

### 保存素材包元数据

**PUT** `/api/packs/{id}/meta`

提交完整的 `meta.json`，大小不超过 8 MiB。保存时，编辑器保留 `extra` 和其他未知的顶层字段。

若校验失败，原文件保持不变。HTTP 422 响应中的 `error.details` 列出每个问题及其位置。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

请求体格式为 `application/json`，参数见 [Meta](#meta)。

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [PackData](#packdata) |
| 400 | BAD_PATH |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 413 | PAYLOAD_TOO_LARGE |
| 422 | VALIDATION_FAILED |
| 500 | INTERNAL |

**HTTP 422 响应示例**

```json
{
  "error": {
    "code": "VALIDATION_FAILED",
    "details": [
      {
        "code": "IMAGE_TAGS_EMPTY",
        "message": "Grid 图片「a.webp」至少需要一个标签",
        "scope": "grid_images[0]",
        "target": {
          "file": "a.webp",
          "kind": "grid"
        }
      }
    ],
    "message": "素材包校验不通过"
  },
  "ok": false,
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

<a id="post_api_packs_id_validate"></a>

### 校验素材包

**POST** `/api/packs/{id}/validate`

编辑器只检查已保存的内容，不修改文件。`data.ok` 表示校验是否通过，`data.issues` 列出发现的问题。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [validationResult](#validationresult) |
| 400 | BAD_PATH |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 500 | INTERNAL |

<a id="post_api_packs_id_inspect"></a>

### 检查素材包能否加载

**POST** `/api/packs/{id}/inspect`

编辑器调用与验证码服务相同的加载器读取素材并建立索引。`data.loadable` 为 `true` 时，可在 `data.counts` 中查看统计结果。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [InspectResult](#inspectresult) |
| 400 | BAD_PATH |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 500 | INTERNAL |

<a id="post_api_packs_id_preview"></a>

### 预览题目和答案

**POST** `/api/packs/{id}/preview`

编辑器从指定素材包中出一道题，并返回题面、源文件名和正确答案。预览网格题时，可在 `tag` 或 `tags` 中填写作品名或角色名。点击题只按区域标签匹配，若有多个目标，不能使用 `match=all`。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

请求体格式为 `application/json`，参数见 [previewRequest](#previewrequest)。

**请求示例**

```json
{
  "kind": "grid",
  "match": "all",
  "tags": [
    "紫发",
    "碧瞳"
  ]
}
```

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [PreviewResult](#previewresult) |
| 400 | BAD_REQUEST / BAD_PATH |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND / PREVIEW_UNAVAILABLE |
| 409 | PREVIEW_UNAVAILABLE |

<a id="post_api_packs_id_compose"></a>

### 在指定素材包中合成网格图

**POST** `/api/packs/{id}/compose`

参数和响应字段与 `POST /grid/generate` 相同。请求体上限为 1 MiB。`asset_url` 指向编辑器的预览图地址。素材不足时，服务端返回 HTTP 409。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

请求体格式为 `application/json`，参数见 [GridImageGenerateRequest](#gridimagegeneraterequest)。

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [GridImageGenerateResult](#gridimagegenerateresult) |
| 400 | BAD_REQUEST / BAD_PATH |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND / PREVIEW_UNAVAILABLE |
| 409 | PREVIEW_UNAVAILABLE |
| 413 | PAYLOAD_TOO_LARGE |
| 500 | INTERNAL |

<a id="get_api_preview_asset_key"></a>

### 读取预览图

**GET** `/api/preview/asset/{key}`

用预览题目或合成网格图时获得的 `asset_key` 下载图片。编辑器只在内存中保存预览图，过期后再访问会收到 HTTP 404。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `key` | path | string | 是 | 出题或合成时返回的 `asset_key` |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | 图片数据（image/jpeg、image/png、image/webp） |
| 401 | UNAUTHORIZED |
| 404 | NOT_FOUND |

<a id="post_api_packs_id_images"></a>

### 上传单张图片

**POST** `/api/packs/{id}/images`

编辑器将图片转换为 WebP，保留原始尺寸。`EDITOR_MAX_UPLOAD_MB` 限制单个文件的大小（默认 32 MiB），`MAX_SOURCE_IMAGE_PIXELS` 指定像素数上限。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

请用 `multipart/form-data` 上传一张图片，字段名为 `file`（必填）。

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 201 | `data` 为 [ImageFile](#imagefile) |
| 400 | BAD_PATH / BAD_REQUEST |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 413 | PAYLOAD_TOO_LARGE |
| 415 | UNSUPPORTED_MEDIA |
| 422 | IMAGE_DECODE_FAILED |
| 500 | INTERNAL |

<a id="get_api_packs_id_file"></a>

### 读取图片或缩略图

**GET** `/api/packs/{id}/file`

省略 `w` 时，编辑器返回当前文件，支持 `ETag` 和范围请求。缩略图的缓存有效期为一天。更新图片后，客户端可更改 URL 中的 `v` 参数，让浏览器重新下载。服务端会忽略该值。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |
| `name` | query | string | 是 | 素材包内的文件名，不含目录 |
| `w` | query | integer | 否 | 传入正整数可获取缩略图，宽度限制在 32–1024 像素之间 |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | 图片数据（image/bmp、image/gif、image/jpeg、image/png、image/webp） |
| 400 | BAD_PATH / BAD_REQUEST |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 422 | IMAGE_DECODE_FAILED |
| 500 | INTERNAL |

<a id="get_api_packs_id_original"></a>

### 读取取景原图

**GET** `/api/packs/{id}/original`

若缓存中没有原图，编辑器会用当前图片创建一份。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |
| `name` | query | string | 是 | 素材包内的文件名，不含目录 |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | 图片数据（image/webp） |
| 400 | BAD_PATH / BAD_REQUEST |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 500 | INTERNAL |

<a id="get_api_packs_id_crop"></a>

### 读取上次裁剪范围

**GET** `/api/packs/{id}/crop`

`data.rect` 包含上次裁剪框的左上角坐标和边长。没有记录时，该值为 `null`。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |
| `name` | query | string | 是 | 素材包内的文件名，不含目录 |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [cropStateResult](#cropstateresult) |
| 400 | BAD_PATH / BAD_REQUEST |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 500 | INTERNAL |

<a id="post_api_packs_id_crop"></a>

### 裁剪图片

**POST** `/api/packs/{id}/crop`

编辑器从 `source` 的取景原图中裁出正方形，写入 `name` 指定的文件。两者同名时更新当前图片。名称不同时保留源文件，若目标已存在则覆盖。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

请求体格式为 `application/json`，参数见 [cropRequest](#croprequest)。

**请求示例**

```json
{
  "name": "detail.webp",
  "quality": 80,
  "size": 160,
  "source": "cat.webp",
  "x": 10,
  "y": 20
}
```

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [ImageFile](#imagefile) |
| 400 | BAD_PATH / BAD_REQUEST / INVALID_CROP |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 422 | IMAGE_DECODE_FAILED |
| 500 | INTERNAL |

<a id="post_api_packs_id_crop_reset"></a>

### 还原裁剪

**POST** `/api/packs/{id}/crop/reset`

用取景原图替换 `name` 指定的文件。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |

请求体格式为 `application/json`，参数见 [resetCropRequest](#resetcroprequest)。

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [ImageFile](#imagefile) |
| 400 | BAD_PATH / BAD_REQUEST |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 500 | INTERNAL |

<a id="delete_api_packs_id_file"></a>

### 删除图片

**DELETE** `/api/packs/{id}/file`

如果 `meta.json` 仍引用该文件，编辑器会拒绝删除并返回 HTTP 409。

| 参数 | 位置 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `id` | path | string | 是 | 素材包 ID |
| `name` | query | string | 是 | 素材包内的文件名，不含目录 |

| HTTP 状态码 | 响应内容 |
| --- | --- |
| 200 | `data` 为 [deleteResult](#deleteresult) |
| 400 | BAD_PATH / BAD_REQUEST |
| 401 | UNAUTHORIZED |
| 404 | PACK_NOT_FOUND |
| 409 | FILE_IN_USE |
| 500 | INTERNAL |

## 错误码

请求失败时，服务端按 [Failure](#failure) 格式返回错误信息。以下是会话过期时的 HTTP 410 响应。

```json
{
  "ok": false,
  "error": {
    "code": "SESSION_EXPIRED",
    "message": "会话不存在或已过期"
  },
  "request_id": "a1b2c3d4",
  "timestamp": "2026-08-01T12:00:00Z"
}
```

| error.code | HTTP | 含义 |
| --- | --- | --- |
| `BAD_PATH` | 400 | 包 ID、文件名或提交内容无效 |
| `BAD_REQUEST` | 400 | 请求参数或 JSON 无效 |
| `FILE_IN_USE` | 409 | 文件仍被素材包引用 |
| `FORBIDDEN` | 403 | 访问被拒绝 |
| `IMAGE_DECODE_FAILED` | 422 | 图片无法解码 |
| `INTERNAL` | 500 | 内部错误，详细原因见服务端日志 |
| `INVALID_CROP` | 400 | 裁剪区域越界或尺寸非法 |
| `METHOD_NOT_ALLOWED` | 405 | 不支持该请求方法 |
| `NOT_FOUND` | 404 | 找不到对应的路由或图片，也可能是图片已过期 |
| `PACK_EXISTS` | 409 | 已存在同名素材包 |
| `PACK_NOT_FOUND` | 404 | 素材包或包内文件不存在 |
| `PAYLOAD_TOO_LARGE` | 413 | 请求体大小、上传文件大小或图片像素数超过上限 |
| `PREVIEW_UNAVAILABLE` | 409 | 无法出题或合成网格图。未启用预览时，HTTP 状态码为 404 |
| `RATE_LIMITED` | 429 | 触发限流 |
| `SERVICE_UNINITIALIZED` | 500 | 服务组件未初始化 |
| `UNAUTHORIZED` | 401 | 缺少令牌或令牌无效 |
| `UNSUPPORTED_MEDIA` | 415 | 图片格式不受支持 |
| `VALIDATION_FAILED` | 422 | 素材包未通过校验，详见 `error.details` |
| `CHALLENGE_MISSING` | 400 | 题目数据缺失 |
| `EMPTY_SESSION` | 400 | session_id 为空 |
| `HIGH_FAIL_RATIO` | 429 | 失败率过高 |
| `IP_MISMATCH` | 403 | IP 与获取验证码时不一致 |
| `MISSING_CLICK` | 400 | 缺少 click |
| `MISSING_GRID` | 400 | 缺少 grid |
| `MISSING_UA` | 403 | 缺少 User-Agent |
| `SESSION_EXPIRED` | 410 | 会话不存在、已过期或尝试次数用尽 |
| `TOKEN_INVALID` | 401 | 会话令牌无效或已过期 |
| `TOO_FAST` | 400 | 验证过快 |
| `TOO_MANY_ATTEMPTS` | 429 | 同一 IP 的验证次数过多 |
| `UA_MISMATCH` | 403 | User-Agent 与获取验证码时不一致 |
| `UNKNOWN_TYPE` | 400 | 题型未知 |

### 答案未通过

若 HTTP 状态码为 200 且 `data.solved` 为 `false`，可按 `data.code` 查找原因。

| data.code | 含义 |
| --- | --- |
| `DUPLICATE_REGION` | 重复点击同一区域 |
| `EMPTY_IMAGE_ID` | 图片 ID 为空 |
| `NO_POINTS` | 未提交点击点 |
| `NO_REGIONS` | 题目没有可点击的区域 |
| `NO_SELECTION` | 未选择图片 |
| `POINT_OUT_OF_REGION` | 点击点不在目标区域内 |
| `TYPE_MISMATCH` | 题型不匹配 |
| `WRONG_CLICK_COUNT` | 点击次数与题目要求不符 |
| `WRONG_COUNT` | 选中的图片数量与答案不符 |
| `WRONG_SELECTION` | 包含错误选项 |

## 数据模型

最后一列标为“是”时，该字段在请求中必填，在响应中始终存在。其余各项取决于接口和题型。

### ChallengeResponse

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `click` | [ClickChallengePublic](#clickchallengepublic) | 否 |
| `expires_at` | date-time | 是 |
| `grid` | [GridChallengePublic](#gridchallengepublic) | 否 |
| `question` | string | 是 |
| `session_id` | string | 是 |
| `token` | string | 否 |
| `type` | `grid` / `click` | 是 |

### ClickChallengePublic

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `image` | [ClickItemPublic](#clickitempublic) | 是 |
| `required` | integer | 否 |

### ClickConfig

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `count` | integer | 否 |
| `question` | string | 否 |

### ClickImageMeta

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `file` | string | 是 |
| `regions` | [Region](#region) 数组 | 是 |
| `work` | string | 否 |

### ClickItemPublic

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `asset_key` | string | 是 |
| `image_id` | string | 是 |

### ClickPoint

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `x` | integer | 是 |
| `y` | integer | 是 |

### ClickVerifyRequest

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `points` | [ClickPoint](#clickpoint) 数组 · 题图上的像素坐标，点数须等于 click.required | 是 |

### CropRect

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `size` | integer | 是 |
| `x` | integer | 是 |
| `y` | integer | 是 |

### Failure

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `error` | [apiError](#apierror) | 是 |
| `ok` | `false` | 是 |
| `request_id` | string | 是 |
| `timestamp` | date-time | 是 |

### GridChallengePublic

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `images` | [GridItemPublic](#griditempublic) 数组 | 是 |

### GridConfig

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `correct_max` | integer | 是 |
| `correct_min` | integer | 是 |
| `question` | string | 否 |
| `size` | integer | 是 |

### GridImageGenerateRequest

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `apply_renderer` | boolean · 是否对整张合成图应用渲染和干扰效果，默认开启 | 否 |
| `background` | string · 背景色，可填 #RGB、#RGBA、#RRGGBB、#RRGGBBAA、black、white 或 transparent | 否 |
| `cols` | integer · columns 的别名 | 否 |
| `columns` | integer · 列数 | 否 |
| `correct_count` | integer · 正确图片的数量。随机选图时，默认按 correct_min 和 correct_max 确定数量。反向题用该区间决定干扰图的张数 | 否 |
| `correct_image_ids` | string 数组 · 正确图片的 ID。若同时提供 image_ids，必须从该列表中选择 | 否 |
| `correct_numbers` | integer 数组 · 正确答案在 image_ids 中的序号，从 1 开始。若同时填写 correct_image_ids，两者须指向同一组图片 | 否 |
| `difficulty` | `easy` / `medium` / `hard` · 仅对本次出题生效，省略时沿用服务端配置 | 否 |
| `dimension` | string · 限定随机选取的范围。填入 tag_groups 中的组名，不能与 tag 或 tags 同时使用 | 否 |
| `distractor_image_ids` | string 数组 · 指定部分干扰图，其余由服务端按难度补齐。不能与 image_ids 同时使用 | 否 |
| `exclude_image_ids` | string 数组 · 随机选图时排除的图片 ID。不能与 image_ids、correct_image_ids 或 distractor_image_ids 同时使用 | 否 |
| `fit` | `cover` / `contain` / `stretch` · 缩放方式，默认 cover | 否 |
| `format` | `webp` / `png` / `jpeg` · 输出格式默认为 webp。导出 JPEG 时，编码器将透明区域合成到白色背景上 | 否 |
| `gap` | integer · 图块间距，0–256 像素 | 否 |
| `image_count` | integer · 图片总数，取值为 1–100。随机选图时默认沿用素材包配置 | 否 |
| `image_ids` | string 数组 · 按顺序列出全部图片，可填 pack_id:image_id 或单独填写 image_id。还须指定目标或正确答案 | 否 |
| `label_background` | string · 编号底色，格式同 background | 否 |
| `label_color` | string · 编号文字颜色，格式同 background | 否 |
| `label_position` | `top_left` / `top_right` / `bottom_left` / `bottom_right` / `center` · 编号位置，默认 top_left | 否 |
| `label_scale` | integer · 编号的缩放倍数，取值为 1–48。设为 0 时按图块尺寸自动调整 | 否 |
| `match` | `any` / `all` · 与 tags 一起使用。any 表示匹配任意一项（默认），all 表示必须全部匹配 | 否 |
| `negate` | boolean · 设为 true 时，符合条件的图片用作干扰项。须指定 tag 或 tags | 否 |
| `padding` | integer · 外边距，0–512 像素 | 否 |
| `quality` | integer · WebP 和 JPEG 的编码质量，取值为 1–100，默认 80。此项不影响 PNG | 否 |
| `rows` | integer · 网格行数。若未指定行列布局，服务端会尽量将图片排成正方形 | 否 |
| `seed` | int64 · 用于复现选图的随机种子 | 否 |
| `show_labels` | boolean · 默认从 1 开始编号。设为 false 可隐藏编号 | 否 |
| `shuffle` | boolean · 合成前默认打乱图片顺序。设为 false 可保留原有排列 | 否 |
| `size` | integer · image_count 的别名。若两项都填，数值须一致 | 否 |
| `tag` | string · 单个标签、作品名或角色名 | 否 |
| `tags` | string 数组 · 去重后最多包含 4 个目标，不能与 tag 同时使用 | 否 |
| `temporary_ttl_seconds` | integer · 临时图片的有效期，取值为 0–86400 秒。设为 0 时沿用 CAPTCHA_TTL | 否 |
| `tile_height` | integer · 单格高度，16–2048 像素，默认 160 | 否 |
| `tile_radius` | integer · 圆角半径，默认 0。取值为 0–256 像素，且不能超过图块短边的一半 | 否 |
| `tile_width` | integer · 单格宽度，16–2048 像素，默认 160 | 否 |

### GridImageGenerateResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `apply_renderer` | boolean | 是 |
| `asset_key` | string | 是 |
| `asset_url` | string | 是 |
| `background` | string | 是 |
| `columns` | integer | 是 |
| `content_type` | string | 是 |
| `correct_count` | integer | 是 |
| `correct_image_ids` | string 数组 | 是 |
| `correct_numbers` | integer 数组 | 是 |
| `created_at` | date-time | 是 |
| `difficulty` | string | 是 |
| `expires_at` | date-time | 是 |
| `fit` | string | 是 |
| `format` | string | 是 |
| `gap` | integer | 是 |
| `height` | integer | 是 |
| `id` | string | 是 |
| `image_count` | integer | 是 |
| `label_background` | string | 是 |
| `label_color` | string | 是 |
| `label_position` | string | 是 |
| `label_scale` | integer | 是 |
| `match` | string | 否 |
| `negate` | boolean | 是 |
| `padding` | integer | 是 |
| `quality` | integer | 是 |
| `question` | string | 是 |
| `rows` | integer | 是 |
| `seed` | int64 | 是 |
| `show_labels` | boolean | 是 |
| `shuffle` | boolean | 是 |
| `tag` | string | 是 |
| `tag_display` | string | 是 |
| `tags` | string 数组 | 是 |
| `tile_height` | integer | 是 |
| `tile_radius` | integer | 是 |
| `tile_width` | integer | 是 |
| `tiles` | [GridImageGeneratedTile](#gridimagegeneratedtile) 数组 | 是 |
| `width` | integer | 是 |

### GridImageGeneratedTile

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `character` | string | 否 |
| `correct` | boolean | 是 |
| `file` | string | 是 |
| `height` | integer | 是 |
| `image_id` | string | 是 |
| `number` | integer | 是 |
| `tags` | string 数组 | 是 |
| `width` | integer | 是 |
| `work` | string | 否 |
| `x` | integer | 是 |
| `y` | integer | 是 |

### GridImageMeta

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `character` | string | 否 |
| `file` | string | 是 |
| `tags` | string 数组 | 是 |
| `work` | string | 否 |

### GridItemPublic

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `asset_key` | string | 是 |
| `image_id` | string | 是 |

### GridVerifyRequest

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `image_ids` | string 数组 · 所选图片的 image_id 列表，仅限本次会话 | 是 |

### ImageFile

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `bytes` | int64 | 是 |
| `height` | integer | 是 |
| `name` | string | 是 |
| `updated_at` | date-time | 是 |
| `width` | integer | 是 |

### IndexerCounts

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `click_images` | integer | 是 |
| `click_tags` | integer | 是 |
| `grid_images` | integer | 是 |
| `grid_tags` | integer | 是 |
| `packs` | integer | 是 |

### InspectResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `counts` | [IndexerCounts](#indexercounts) | 否 |
| `error` | string | 否 |
| `issues` | [Issue](#issue) 数组 | 是 |
| `loadable` | boolean | 是 |

### Issue

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `code` | string | 是 |
| `message` | string | 是 |
| `scope` | string | 是 |
| `target` | [Target](#target) | 否 |

### Meta

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `author` | string | 否 |
| `click` | [ClickConfig](#clickconfig) | 否 |
| `click_images` | [ClickImageMeta](#clickimagemeta) 数组 | 否 |
| `description` | string | 否 |
| `grid` | [GridConfig](#gridconfig) | 否 |
| `grid_images` | [GridImageMeta](#gridimagemeta) 数组 | 否 |
| `pack_name` | string | 是 |
| `tag_defs` | 对象，值为 [TagDef](#tagdef) | 否 |
| `tag_groups` | 对象，值为 string 数组 | 否 |
| `version` | string | 否 |

### Metrics

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `active_sessions` | int64 | 否 |
| `assets_served` | int64 | 是 |
| `challenges_click` | int64 | 是 |
| `challenges_generated` | int64 | 是 |
| `challenges_grid` | int64 | 是 |
| `grid_images_generated` | int64 | 是 |
| `verifications_fail` | int64 | 是 |
| `verifications_ok` | int64 | 是 |

### PackData

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `files` | [ImageFile](#imagefile) 数组 | 是 |
| `id` | string | 是 |
| `issues` | [Issue](#issue) 数组 | 是 |
| `meta` | [Meta](#meta) | 是 |
| `total_bytes` | int64 | 是 |
| `updated_at` | date-time | 是 |

### PackSummary

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `broken` | string | 否 |
| `click_images` | integer | 是 |
| `dangling_tags` | integer | 是 |
| `grid_images` | integer | 是 |
| `id` | string | 是 |
| `issues` | integer | 是 |
| `pack_name` | string | 是 |
| `tags` | integer | 是 |
| `updated_at` | date-time | 是 |

### PreviewClick

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `asset_key` | string | 是 |
| `file` | string | 是 |
| `image_id` | string | 是 |
| `regions` | [Region](#region) 数组 | 是 |
| `required` | integer | 是 |

### PreviewGrid

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `correct_numbers` | integer 数组 | 是 |
| `images` | [PreviewGridImage](#previewgridimage) 数组 | 是 |

### PreviewGridImage

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `asset_key` | string | 是 |
| `correct` | boolean | 是 |
| `file` | string | 是 |
| `image_id` | string | 是 |

### PreviewResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `click` | [PreviewClick](#previewclick) | 否 |
| `expires_at` | date-time | 是 |
| `grid` | [PreviewGrid](#previewgrid) | 否 |
| `question` | string | 是 |
| `tag` | string | 是 |
| `type` | `grid` / `click` | 是 |

### Region

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `height` | integer | 是 |
| `tag` | string | 是 |
| `width` | integer | 是 |
| `x` | integer | 是 |
| `y` | integer | 是 |

### TagDef

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `implies` | string 数组 | 否 |
| `name` | string | 是 |
| `similar` | string 数组 | 否 |

### Target

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `file` | string | 否 |
| `index` | integer | 否 |
| `kind` | string | 否 |
| `tag` | string | 否 |

### VerifyResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `code` | [答错原因](#答案未通过) | 否 |
| `correct` | integer | 否 |
| `reason` | string | 否 |
| `solved` | boolean | 是 |
| `total` | integer | 否 |

### apiError

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `code` | string | 是 |
| `details` | [Issue](#issue) 数组 | 否 |
| `message` | string | 是 |

### createPackRequest

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `id` | string · 新素材包的目录名 | 是 |

### cropRequest

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `name` | string · 裁剪后的文件名 | 是 |
| `quality` | integer · WebP 编码质量，取值为 1–100。省略或超出范围时沿用编辑器配置 | 否 |
| `size` | integer · 正方形裁剪框的边长，单位为像素 | 是 |
| `source` | string · 源图片的文件名 | 是 |
| `x` | integer · 裁剪框左上角横坐标，默认 0 | 否 |
| `y` | integer · 裁剪框左上角纵坐标，默认 0 | 否 |

### cropStateResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `rect` | [CropRect](#croprect) 或 null | 是 |

### deleteResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `deleted` | string | 是 |

### healthResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `method` | string | 是 |
| `status` | integer | 是 |
| `text` | string | 是 |

### overviewResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `difficulty` | string | 是 |
| `max_upload_mb` | int64 | 是 |
| `packs` | integer | 是 |
| `packs_dir` | string | 是 |
| `preview` | boolean | 是 |
| `token_required` | boolean | 是 |
| `version` | string | 是 |

### packListResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `packs` | [PackSummary](#packsummary) 数组 | 是 |

### previewRequest

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `difficulty` | `easy` / `medium` / `hard` · 仅对本次出题生效，省略时沿用服务端配置 | 否 |
| `dimension` | string · 从 tag_groups 中指定的分组随机选择目标，不能同时指定具体标签、作品或角色 | 否 |
| `kind` | `grid` / `click` / `random` · 默认为 random，服务端根据可用素材随机选择题型 | 否 |
| `match` | `any` / `all` · 与 tags 一起使用。any 表示匹配任意一项（默认），all 表示必须全部匹配 | 否 |
| `negate` | boolean · 设为 true 时出反向题，要求选出或点击不符合条件的部分。须先指定目标 | 否 |
| `tag` | string · 单个标签、作品名或角色名 | 否 |
| `tags` | string 数组 · 最多包含 4 个目标，不能与 tag 同时使用 | 否 |

### resetCropRequest

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `name` | string · 要还原的文件名 | 是 |

### validationResult

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `issues` | [Issue](#issue) 数组 | 是 |
| `ok` | boolean | 是 |

### verifyRequest

| 字段 | 类型与说明 | 必填或始终返回 |
| --- | --- | --- |
| `click` | [ClickVerifyRequest](#clickverifyrequest) | 否 |
| `grid` | [GridVerifyRequest](#gridverifyrequest) | 否 |
| `session_id` | string · 出题时返回的会话 ID | 是 |
| `token` | string · 若获取验证码时收到了 token，请原样传回 | 否 |
