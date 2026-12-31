package http

import (
	"slices"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/gin-gonic/gin"
	"moetcha/core"
	"moetcha/editor"
)

// 同一处理函数注册到多个方法时，共享请求、响应和使用说明。路径和方法由 Gin 提供。
type endpoint struct {
	handler                       gin.HandlerFunc
	summary, description          string
	query                         []*openapi3.Parameter
	body, data                    any
	created, apiToken             bool
	errors                        []string
	curl                          []string
	requestExamples, dataExamples map[string]any
}

type imageBody []string
type uploadBody struct{}

var renderedImage = imageBody{"image/webp", "image/png", "image/jpeg"}

var requestErrors = map[string]struct {
	status  int
	message string
}{
	CodeBadRequest:           {400, "请求参数或 JSON 无效"},
	CodeUnauthorized:         {401, "缺少令牌或令牌无效"},
	CodeForbidden:            {403, "访问被拒绝"},
	CodeNotFound:             {404, "找不到对应的路由或图片，也可能是图片已过期"},
	CodeMethodNotAllowed:     {405, "不支持该请求方法"},
	CodeRateLimited:          {429, "触发限流"},
	CodePayloadTooLarge:      {413, "请求体大小、上传文件大小或图片像素数超过上限"},
	CodeInternal:             {500, "内部错误，详细原因见服务端日志"},
	CodeServiceUninitialized: {500, "服务组件未初始化"},
	CodePackNotFound:         {404, "素材包或包内文件不存在"},
	CodePackExists:           {409, "已存在同名素材包"},
	CodeValidationFailed:     {422, "素材包未通过校验，详见 `error.details`"},
	CodeBadPath:              {400, "包 ID、文件名或提交内容无效"},
	CodeFileInUse:            {409, "文件仍被素材包引用"},
	CodeUnsupportedMedia:     {415, "图片格式不受支持"},
	CodeImageDecodeFailed:    {422, "图片无法解码"},
	CodeInvalidCrop:          {400, "裁剪区域越界或尺寸非法"},
	CodePreviewUnavailable:   {409, "无法出题或合成网格图。未启用预览时，HTTP 状态码为 404"},
}

var verificationErrors = map[string]string{
	core.CodeEmptySession: "session_id 为空", core.CodeSessionExpired: "会话不存在、已过期或尝试次数用尽",
	core.CodeTooFast: "验证过快", core.CodeIPMismatch: "IP 与获取验证码时不一致",
	core.CodeMissingUA: "缺少 User-Agent", core.CodeUAMismatch: "User-Agent 与获取验证码时不一致",
	core.CodeTooManyAttempts: "同一 IP 的验证次数过多", core.CodeHighFailRatio: "失败率过高",
	core.CodeTokenInvalid: "会话令牌无效或已过期", core.CodeChallengeMissing: "题目数据缺失",
	core.CodeMissingGrid: "缺少 grid", core.CodeMissingClick: "缺少 click", core.CodeUnknownType: "题型未知",
}

var unsolvedReasons = map[string]string{
	core.CodeTypeMismatch: "题型不匹配", core.CodeNoSelection: "未选择图片",
	core.CodeEmptyImageID: "图片 ID 为空", core.CodeWrongCount: "选中的图片数量与答案不符",
	core.CodeWrongSelection: "包含错误选项", core.CodeNoRegions: "题目没有可点击的区域",
	core.CodeNoPoints: "未提交点击点", core.CodePointOutOfRegion: "点击点不在目标区域内",
	core.CodeWrongClickCount: "点击次数与题目要求不符", core.CodeDuplicateRegion: "重复点击同一区域",
}

func serveEndpoints(r *Router, query []*openapi3.Parameter) []endpoint {
	const session = "2f0c8e1b9a9c4e1f1a3b2c4d5e6f7788"
	const expires = "2026-08-01T12:02:00Z"
	const image = "e3b0c44298fc1c14"
	return []endpoint{
		{
			handler: r.handleChallenge, summary: "获取验证码", query: query, data: core.ChallengeResponse{},
			description: "`tag`、`work`、`character` 和 `tags` 最多选一项。若不指定目标，可用 `dimension` 限定随机出题的范围。参数组合无效或没有符合条件的素材时，服务端返回 HTTP 400。\n\n" +
				"**网格题（Grid）** 可按标签、作品名或角色名出题。难度越高，系统越倾向于用相似的图片作干扰项，例如同一作品中的其他角色。\n\n" +
				"**点击题（Click）** 不支持 `work`、`character`，也不能要求一个区域同时匹配多个标签（`match=all`）。素材包未设置 `count` 时，`easy` 可能减少所需的点击次数，`medium` 和 `hard` 则要求点选全部符合条件的区域。\n\n" +
				"复合题和反向题使用内置模板。其他题目按素材包中的 `question` 生成题面。\n\n" +
				"根据 `data.type` 读取 `data.grid` 或 `data.click`，用 `asset_key` 下载图片。`image_id` 是 16 位十六进制随机标识，仅在本次会话内有效。回答网格题时，请原样传回所选图片的 ID。\n\n" +
				"`expires_at` 表示过期时间，采用 RFC 3339 格式。仅当 `CAPTCHA_TOKEN_ENABLED=true` 时，响应中才可能包含 `token`。",
			errors: []string{CodeBadRequest, CodeRateLimited, CodeServiceUninitialized, CodeInternal},
			curl: []string{
				`curl "$URL"`,
				`curl -G "$URL" --data-urlencode "type=grid" --data-urlencode "tag=紫发"`,
				`curl -G "$URL" --data-urlencode "tags=紫发,碧瞳" -d "match=all"`,
				`curl -G "$URL" --data-urlencode "tag=金发" -d "negate=true"`,
				`curl -G "$URL" --data-urlencode "dimension=发色"`,
			},
			dataExamples: map[string]any{
				"Grid": core.ChallengeResponse{SessionID: session, Type: core.ChallengeGrid, Question: "请选择所有包含【猫】的图片", ExpiresAt: expires,
					Grid: &core.GridChallengePublic{Images: []core.GridItemPublic{{ImageID: image, AssetKey: "a1b2c3d4"}, {ImageID: "51df028fa67e2d0a", AssetKey: "b2c3d4e5"}}}, Token: "signed-token"},
				"Click": core.ChallengeResponse{SessionID: session, Type: core.ChallengeClick, Question: "请点击图中 2 个「猫」", ExpiresAt: expires,
					Click: &core.ClickChallengePublic{Image: core.ClickItemPublic{ImageID: image, AssetKey: "a1b2c3d4"}, Required: 2}},
			},
		},
		{
			handler: r.handleVerify, summary: "提交答案", body: verifyRequest{}, data: core.VerifyResult{},
			description: "请求体最多 1 MiB。网格题的答案填在 `grid.image_ids` 中，点击题的坐标填在 `click.points` 中。无须指定 `type`。如果同时提供两项，服务端只读取与当前题型对应的字段。\n\n" +
				"坐标以题图左上角为原点，单位为像素。请按 `click.required` 指定的次数点击，每次选中一个不同的目标区域。\n\n" +
				"**无论答对还是答错，服务端都返回 HTTP 200。** 请查看 `data.solved` 判断结果。\n\n" +
				"- `true` 表示验证通过。响应包含 `data.correct` 和 `data.total`，本次会话随即结束。\n" +
				"- `false` 表示答案有误。`data.code` 和 `data.reason` 说明原因。服务端不会透露答对了几项或共有几项。\n\n" +
				"答错后可在同一会话中重试。`CAPTCHA_MAX_ATTEMPTS` 指定验证上限，默认为 3 次。若会话已过期或已达上限，再次提交时服务端会返回 HTTP 410。此时请重新获取验证码。",
			errors: []string{CodeBadRequest, CodePayloadTooLarge, CodeInternal, core.CodeEmptySession, core.CodeSessionExpired, core.CodeTooFast,
				core.CodeMissingUA, core.CodeUAMismatch, core.CodeIPMismatch, core.CodeTooManyAttempts, core.CodeHighFailRatio, core.CodeRateLimited,
				core.CodeTokenInvalid, core.CodeMissingGrid, core.CodeMissingClick, core.CodeChallengeMissing, core.CodeUnknownType},
			curl: []string{`curl "$URL" -H "Content-Type: application/json" -d '{"session_id":"...","grid":{"image_ids":["e3b0c44298fc1c14"]}}'`},
			requestExamples: map[string]any{
				"Grid":  verifyRequest{SessionID: session, Token: "signed-token", Grid: &core.GridVerifyRequest{ImageIDs: []string{image}}},
				"Click": map[string]any{"session_id": session, "click": core.ClickVerifyRequest{Points: []core.ClickPoint{{X: 42, Y: 73}, {X: 180, Y: 65}}}},
			},
			dataExamples: map[string]any{
				"Correct":   core.VerifyResult{Solved: true, Correct: 1, Total: 1},
				"Incorrect": core.VerifyResult{Code: core.CodeWrongCount, Reason: "数量不匹配"},
			},
		},
		{
			handler: r.handleAsset, summary: "读取临时图片", data: renderedImage,
			curl:        []string{`curl "$URL" --output image.webp`},
			description: "将路径中的 `{key}` 替换为 `asset_key`。此接口无须鉴权，任何持有链接的人都能在有效期内多次下载图片。\n\n`CAPTCHA_TTL` 指定图片的有效期，默认为 2 分钟。资源过期或不存在时，服务端均返回 HTTP 404。",
			errors:      []string{CodeNotFound, CodeServiceUninitialized},
		},
		{
			handler: r.handleGridGenerate, summary: "合成带编号的网格图", apiToken: true, body: core.GridImageGenerateRequest{}, data: core.GridImageGenerateResult{},
			description: "请求体最多 1 MiB。发送空对象 `{}` 可让服务端随机选图。合成后，用 `asset_url` 下载网格图。`correct_numbers` 和 `tiles[].number` 均从 1 开始编号。只有指定多个目标时，响应才包含 `match`。\n\n" +
				"此接口适合内部工具使用。响应中含有正确答案和真实素材 ID。后者由包 ID和去掉扩展名的文件名组成，例如 `animals:cat` 对应素材包 `animals` 中的 `cat.webp`。请限制访问，避免向验证码客户端泄露答案。",
			requestExamples: map[string]any{"Grid": map[string]any{"tag": "猫", "image_count": 2, "correct_count": 1, "columns": 2}},
			dataExamples:    map[string]any{"Grid": gridExample()},
			errors:          []string{CodeBadRequest, CodePayloadTooLarge, CodeRateLimited, CodeInternal, CodeServiceUninitialized},
		},
		{
			handler: r.handleMetrics, summary: "查看运行指标", apiToken: true, data: new(core.Metrics).Snapshot(),
			description:  "计数器记录进程启动以来的累计值，重启后清零。若存储后端支持会话统计，`active_sessions` 显示当前活跃会话数。",
			dataExamples: map[string]any{"Snapshot": new(core.Metrics).Snapshot()},
		},
		{
			handler: r.handleHealth, summary: "健康检查", data: healthResult{},
			curl:         []string{`curl -X POST "$URL"`},
			description:  "`data.method` 显示本次请求使用的 HTTP 方法。`HEAD` 仅返回响应头。启用 CORS 后，`OPTIONS` 的状态码为 204。\n\nOpenAPI 3.0 未定义 `CONNECT`，因此规范文件用扩展字段 `x-connect` 记录它。",
			dataExamples: map[string]any{"GET": health("GET")},
		},
	}
}

func gridExample() core.GridImageGenerateResult {
	created := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	return core.GridImageGenerateResult{
		ID: "faed8f3c4d1245aea1f846f190a7a13f", AssetKey: "a1b2c3d4", AssetURL: "http://localhost:8080/asset/a1b2c3d4", ContentType: "image/webp",
		CreatedAt: created, ExpiresAt: created.Add(2 * time.Minute), Tag: "猫", TagDisplay: "猫", Tags: []string{"猫"}, Question: "请选出所有「猫」",
		Difficulty: core.DiffEasy, Seed: 9, ImageCount: 2, CorrectCount: 1, CorrectNumbers: []int{1}, CorrectImageIDs: []string{"animals:cat"},
		Width: 320, Height: 160, Rows: 1, Columns: 2, TileWidth: 160, TileHeight: 160, Fit: "cover", Background: "#f2f2f2ff", Format: "webp", Quality: 80,
		Shuffle: true, ShowLabels: true, LabelScale: 3, LabelPosition: "top_left", LabelColor: "#ffffffff", LabelBackground: "#000000be", ApplyRenderer: true,
		Tiles: []core.GridImageGeneratedTile{
			{Number: 1, ImageID: "animals:cat", File: "cat.webp", Tags: []string{"猫"}, Work: "喵之家", Character: "小喵", Correct: true, Width: 160, Height: 160},
			{Number: 2, ImageID: "animals:dog", File: "dog.webp", Tags: []string{"狗"}, X: 160, Width: 160, Height: 160},
		},
	}
}

func editorEndpoints(r *EditorRouter) []endpoint {
	name := openapi3.NewQueryParameter("name").WithRequired(true).WithSchema(openapi3.NewStringSchema()).WithDescription("素材包内的文件名，不含目录")
	width := openapi3.NewQueryParameter("w").WithSchema(openapi3.NewIntegerSchema()).WithDescription("传入正整数可获取缩略图，宽度限制在 32–1024 像素之间")
	fileQuery := []*openapi3.Parameter{name}
	packErrors := []string{CodeBadPath, CodePackNotFound, CodeInternal}
	fileErrors := slices.Clip(append(packErrors, CodeBadRequest))
	return []endpoint{
		{
			handler: r.handleOverview, summary: "查看编辑器概况", data: overviewResult{}, errors: []string{CodeInternal},
			description: "查看版本、素材包目录及数量、单个文件的上传上限和默认难度。`token_required` 表示是否需要令牌，`preview` 表示能否预览。",
		},
		{
			handler: r.handleListPacks, summary: "列出素材包", data: packListResult{}, errors: []string{CodeInternal},
			description: "列表按 ID 排序。每项列出图片、标签、悬空标签和校验问题的数量，以及最近更新时间。",
		},
		{
			handler: r.handleCreatePack, summary: "新建素材包", body: createPackRequest{}, data: editor.PackData{}, created: true,
			description: "编辑器以 `id` 为目录名创建空素材包，并将默认配置写入 `meta.json`。", requestExamples: map[string]any{"NewPack": createPackRequest{ID: "demo"}},
			errors: []string{CodeBadRequest, CodeBadPath, CodePackExists, CodeInternal},
		},
		{handler: r.handleGetPack, summary: "读取素材包", description: "返回元数据、文件清单和校验问题。", data: editor.PackData{}, errors: packErrors},
		{handler: r.handleDeletePack, summary: "删除素材包", description: "编辑器会删除整个目录及其中的所有文件。此操作无法撤销。", data: deleteResult{}, errors: packErrors},
		{
			handler: r.handleSaveMeta, summary: "保存素材包元数据", body: editor.Meta{}, data: editor.PackData{},
			description: "提交完整的 `meta.json`，大小不超过 8 MiB。保存时，编辑器保留 `extra` 和其他未知的顶层字段。\n\n若校验失败，原文件保持不变。HTTP 422 响应中的 `error.details` 列出每个问题及其位置。",
			errors:      append(packErrors, CodePayloadTooLarge, CodeValidationFailed),
		},
		{handler: r.handleValidatePack, summary: "校验素材包", description: "编辑器只检查已保存的内容，不修改文件。`data.ok` 表示校验是否通过，`data.issues` 列出发现的问题。", data: validationResult{}, errors: packErrors},
		{handler: r.handleInspectPack, summary: "检查素材包能否加载", description: "编辑器调用与验证码服务相同的加载器读取素材并建立索引。`data.loadable` 为 `true` 时，可在 `data.counts` 中查看统计结果。", data: editor.InspectResult{}, errors: packErrors},
		{
			handler: r.handlePreview, summary: "预览题目和答案", body: previewRequest{}, data: editor.PreviewResult{},
			description:     "编辑器从指定素材包中出一道题，并返回题面、源文件名和正确答案。预览网格题时，可在 `tag` 或 `tags` 中填写作品名或角色名。点击题只按区域标签匹配，若有多个目标，不能使用 `match=all`。",
			requestExamples: map[string]any{"Preview": map[string]any{"kind": "grid", "tags": []string{"紫发", "碧瞳"}, "match": "all"}},
			errors:          []string{CodeBadRequest, CodeBadPath, CodePackNotFound, CodePreviewUnavailable},
		},
		{
			handler: r.handleCompose, summary: "在指定素材包中合成网格图", body: core.GridImageGenerateRequest{}, data: core.GridImageGenerateResult{},
			description: "参数和响应字段与 `POST /grid/generate` 相同。请求体上限为 1 MiB。`asset_url` 指向编辑器的预览图地址。素材不足时，服务端返回 HTTP 409。",
			errors:      []string{CodeBadRequest, CodeBadPath, CodePackNotFound, CodePreviewUnavailable, CodePayloadTooLarge, CodeInternal},
		},
		{handler: r.handlePreviewAsset, summary: "读取预览图", description: "用预览题目或合成网格图时获得的 `asset_key` 下载图片。编辑器只在内存中保存预览图，过期后再访问会收到 HTTP 404。", data: renderedImage, errors: []string{CodeNotFound}},
		{
			handler: r.handleUploadImage, summary: "上传单张图片", body: uploadBody{}, data: editor.ImageFile{}, created: true,
			description: "编辑器将图片转换为 WebP，保留原始尺寸。`EDITOR_MAX_UPLOAD_MB` 限制单个文件的大小（默认 32 MiB），`MAX_SOURCE_IMAGE_PIXELS` 指定像素数上限。",
			errors:      append(fileErrors, CodePayloadTooLarge, CodeUnsupportedMedia, CodeImageDecodeFailed),
		},
		{
			handler: r.handleGetFile, summary: "读取图片或缩略图", query: []*openapi3.Parameter{name, width}, data: slices.Concat(renderedImage, imageBody{"image/gif", "image/bmp"}),
			description: "省略 `w` 时，编辑器返回当前文件，支持 `ETag` 和范围请求。缩略图的缓存有效期为一天。更新图片后，客户端可更改 URL 中的 `v` 参数，让浏览器重新下载。服务端会忽略该值。",
			errors:      append(fileErrors, CodeImageDecodeFailed),
		},
		{handler: r.handleGetOriginal, summary: "读取取景原图", description: "若缓存中没有原图，编辑器会用当前图片创建一份。", query: fileQuery, data: imageBody{"image/webp"}, errors: fileErrors},
		{handler: r.handleGetCropState, summary: "读取上次裁剪范围", description: "`data.rect` 包含上次裁剪框的左上角坐标和边长。没有记录时，该值为 `null`。", query: fileQuery, data: cropStateResult{}, errors: fileErrors},
		{
			handler: r.handleCrop, summary: "裁剪图片", body: cropRequest{}, data: editor.ImageFile{},
			description:     "编辑器从 `source` 的取景原图中裁出正方形，写入 `name` 指定的文件。两者同名时更新当前图片。名称不同时保留源文件，若目标已存在则覆盖。",
			requestExamples: map[string]any{"Crop": cropRequest{Source: "cat.webp", Name: "detail.webp", X: 10, Y: 20, Size: 160, Quality: 80}},
			errors:          append(fileErrors, CodeInvalidCrop, CodeImageDecodeFailed),
		},
		{handler: r.handleResetCrop, summary: "还原裁剪", description: "用取景原图替换 `name` 指定的文件。", body: resetCropRequest{}, data: editor.ImageFile{}, errors: fileErrors},
		{handler: r.handleDeleteFile, summary: "删除图片", description: "如果 `meta.json` 仍引用该文件，编辑器会拒绝删除并返回 HTTP 409。", query: fileQuery, data: deleteResult{}, errors: append(fileErrors, CodeFileInUse)},
	}
}
