package http

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"moetcha/core"
	"moetcha/editor"
)

// 编辑器专用错误码。与通用码共用同一信封。
const (
	CodePackNotFound       = "PACK_NOT_FOUND"
	CodePackExists         = "PACK_EXISTS"
	CodeValidationFailed   = "VALIDATION_FAILED"
	CodeBadPath            = "BAD_PATH"
	CodeFileInUse          = "FILE_IN_USE"
	CodeUnsupportedMedia   = "UNSUPPORTED_MEDIA"
	CodeImageDecodeFailed  = "IMAGE_DECODE_FAILED"
	CodeInvalidCrop        = "INVALID_CROP"
	CodePreviewUnavailable = "PREVIEW_UNAVAILABLE"
)

// EditorRouterConfig 是编辑器 HTTP 层的依赖集合。
type EditorRouterConfig struct {
	Store          *editor.Store
	Preview        *editor.Preview
	Assets         fs.FS
	Token          string
	Version        string
	Difficulty     string
	MaxUploadBytes int64
}

// EditorRouter 是 `moetcha editor` 的独立 gin 引擎。
// 它绝不注册验证码端点，也不与 serve 共享连接。
type EditorRouter struct {
	Engine *gin.Engine
	cfg    EditorRouterConfig
}

const (
	maxMetaBodyBytes = 8 << 20
	uploadOverhead   = 1 << 20
)

// NewEditorRouter 构造编辑器路由。
func NewEditorRouter(cfg EditorRouterConfig) *EditorRouter {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(RequestIDMiddleware())
	r.Use(editorSecurityHeaders())
	r.Use(LoggingMiddleware(core.IPResolveConfig{}))

	router := &EditorRouter{Engine: r, cfg: cfg}

	api := r.Group("/api", editorAuthMiddleware(cfg.Token))
	{
		api.GET("/overview", router.handleOverview)
		api.GET("/packs", router.handleListPacks)
		api.POST("/packs", router.handleCreatePack)
		api.DELETE("/packs/:id", router.handleDeletePack)
		api.GET("/packs/:id", router.handleGetPack)
		api.PUT("/packs/:id/meta", router.handleSaveMeta)
		api.POST("/packs/:id/validate", router.handleValidatePack)
		api.POST("/packs/:id/inspect", router.handleInspectPack)
		api.POST("/packs/:id/preview", router.handlePreview)
		api.POST("/packs/:id/compose", router.handleCompose)
		api.GET("/preview/asset/:key", router.handlePreviewAsset)
		api.POST("/packs/:id/images", router.handleUploadImage)
		api.GET("/packs/:id/file", router.handleGetFile)
		api.GET("/packs/:id/original", router.handleGetOriginal)
		api.POST("/packs/:id/crop", router.handleCrop)
		api.GET("/packs/:id/crop", router.handleGetCropState)
		api.POST("/packs/:id/crop/reset", router.handleResetCrop)
		api.DELETE("/packs/:id/file", router.handleDeleteFile)
	}

	// SPA + 静态资源。用 NoRoute 而不是通配路由，避免与 /api 的静态段冲突。
	r.NoRoute(router.handleStaticOrNotFound)
	r.NoMethod(func(c *gin.Context) {
		respondErr(c, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "不支持的请求方法："+c.Request.Method)
	})
	r.HandleMethodNotAllowed = true
	return router
}

// editorSecurityHeaders 与线上一致的 sniffing/点击劫持防护，但不写 no-store——
// 编辑器静态资源需要长缓存，缓存头由各 handler 自行设置。
func editorSecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		c.Next()
	}
}

// editorTokenCookie 让 <img src> 这类无法自定义请求头的资源请求也能通过鉴权：
// 前端带着 X-Editor-Token 调用任意接口后，服务端把令牌种进 HttpOnly cookie。
const editorTokenCookie = "moetcha_editor_token"

// editorAuthMiddleware 在配置了 EDITOR_TOKEN 时校验 X-Editor-Token（或同名 cookie）。
// 令牌比较用常量时间，避免计时侧信道。
func editorAuthMiddleware(token string) gin.HandlerFunc {
	token = strings.TrimSpace(token)
	return func(c *gin.Context) {
		if token == "" {
			c.Next()
			return
		}
		got := strings.TrimSpace(c.GetHeader("X-Editor-Token"))
		if got == "" {
			if cookie, err := c.Cookie(editorTokenCookie); err == nil {
				got = strings.TrimSpace(cookie)
			}
		}
		if got == "" {
			respondErr(c, http.StatusUnauthorized, CodeUnauthorized, "需要编辑器令牌")
			c.Abort()
			return
		}
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			c.SetSameSite(http.SameSiteStrictMode)
			c.SetCookie(editorTokenCookie, "", -1, "/", "", false, true)
			respondErr(c, http.StatusUnauthorized, CodeUnauthorized, "编辑器令牌无效")
			c.Abort()
			return
		}
		c.SetSameSite(http.SameSiteStrictMode)
		c.SetCookie(editorTokenCookie, token, 12*3600, "/", "", false, true)
		c.Next()
	}
}

// respondEditorErr 把 editor 包的领域错误映射成 HTTP 状态 + 错误码。
func respondEditorErr(c *gin.Context, err error) {
	var verr *editor.ValidationError
	switch {
	case errors.As(err, &verr):
		respondErrWithDetails(c, http.StatusUnprocessableEntity, CodeValidationFailed, verr.Error(), verr.Issues)
	case errors.Is(err, editor.ErrNotFound):
		respondErr(c, http.StatusNotFound, CodePackNotFound, err.Error())
	case errors.Is(err, editor.ErrExists):
		respondErr(c, http.StatusConflict, CodePackExists, err.Error())
	case errors.Is(err, editor.ErrBadPath):
		respondErr(c, http.StatusBadRequest, CodeBadPath, err.Error())
	case errors.Is(err, editor.ErrFileInUse):
		respondErr(c, http.StatusConflict, CodeFileInUse, err.Error())
	case errors.Is(err, editor.ErrUnsupportedMedia):
		respondErr(c, http.StatusUnsupportedMediaType, CodeUnsupportedMedia, err.Error())
	case errors.Is(err, editor.ErrDecode):
		respondErr(c, http.StatusUnprocessableEntity, CodeImageDecodeFailed, err.Error())
	case errors.Is(err, editor.ErrTooManyPixels), errors.Is(err, editor.ErrUploadTooLarge):
		respondErr(c, http.StatusRequestEntityTooLarge, CodePayloadTooLarge, err.Error())
	case errors.Is(err, editor.ErrInvalidCrop):
		respondErr(c, http.StatusBadRequest, CodeInvalidCrop, err.Error())
	default:
		logInternalError(c, err)
		respondErr(c, http.StatusInternalServerError, CodeInternal, "内部错误")
	}
}

// ───────────────────────── 元信息 ─────────────────────────

type overviewResult struct {
	Version       string `json:"version"`
	PacksDir      string `json:"packs_dir"`
	Packs         int    `json:"packs"`
	TokenRequired bool   `json:"token_required"`
	MaxUploadMB   int64  `json:"max_upload_mb"`
	Difficulty    string `json:"difficulty"`
	Preview       bool   `json:"preview"`
}

func (r *EditorRouter) handleOverview(c *gin.Context) {
	packs, err := r.cfg.Store.List()
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, overviewResult{
		Version:       r.cfg.Version,
		PacksDir:      r.cfg.Store.Root(),
		Packs:         len(packs),
		TokenRequired: strings.TrimSpace(r.cfg.Token) != "",
		MaxUploadMB:   r.cfg.MaxUploadBytes / (1 << 20),
		Difficulty:    r.cfg.Difficulty,
		Preview:       r.cfg.Preview != nil,
	})
}

// ───────────────────────── 素材包 ─────────────────────────

type packListResult struct {
	Packs []editor.PackSummary `json:"packs"`
}

type createPackRequest struct {
	ID string `json:"id" doc:"新素材包的目录名" required:"true"`
}

type deleteResult struct {
	Deleted string `json:"deleted"`
}

type validationResult struct {
	Issues []editor.Issue `json:"issues"`
	OK     bool           `json:"ok"`
}

func (r *EditorRouter) handleListPacks(c *gin.Context) {
	packs, err := r.cfg.Store.List()
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, packListResult{Packs: packs})
}

func (r *EditorRouter) handleCreatePack(c *gin.Context) {
	var req createPackRequest
	if !bindJSONBody(c, &req) {
		return
	}
	data, err := r.cfg.Store.Create(strings.TrimSpace(req.ID))
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusCreated, data)
}

func (r *EditorRouter) handleDeletePack(c *gin.Context) {
	if err := r.cfg.Store.DeletePack(c.Param("id")); err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, deleteResult{Deleted: c.Param("id")})
}

func (r *EditorRouter) handleGetPack(c *gin.Context) {
	data, err := r.cfg.Store.Load(c.Param("id"))
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, data)
}

func (r *EditorRouter) handleSaveMeta(c *gin.Context) {
	body, err := readBodyLimited(c, maxMetaBodyBytes)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	data, err := r.cfg.Store.SaveMeta(c.Param("id"), body)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, data)
}

func (r *EditorRouter) handleValidatePack(c *gin.Context) {
	issues, err := r.cfg.Store.ValidatePack(c.Param("id"))
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, validationResult{Issues: issues, OK: len(issues) == 0})
}

func (r *EditorRouter) handleInspectPack(c *gin.Context) {
	result, err := r.cfg.Store.Inspect(c.Param("id"))
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, result)
}

// ───────────────────────── 出题预览 / 网格合成 ─────────────────────────

// previewRequest 是题目预览的请求体，目标约束与 /challenge 的查询参数同义：
// tag 与 tags 二选一，dimension 只在没有目标时限定随机池，negate 反转目标语义。
// 作品与角色经伪标签出题，直接写在 tag / tags 里即可。
type previewRequest struct {
	Kind       string   `json:"kind" doc:"默认为 random，服务端根据可用素材随机选择题型" enum:"grid,click,random"`
	Difficulty string   `json:"difficulty" doc:"仅对本次出题生效，省略时沿用服务端配置" enum:"easy,medium,hard"`
	Tag        string   `json:"tag" doc:"单个标签、作品名或角色名"`
	Tags       []string `json:"tags" doc:"最多包含 4 个目标，不能与 tag 同时使用"`
	Match      string   `json:"match" doc:"与 tags 一起使用。any 表示匹配任意一项（默认），all 表示必须全部匹配" enum:"any,all"`
	Negate     bool     `json:"negate" doc:"设为 true 时出反向题，要求选出或点击不符合条件的部分。须先指定目标"`
	Dimension  string   `json:"dimension" doc:"从 tag_groups 中指定的分组随机选择目标，不能同时指定具体标签、作品或角色"`
}

func (r *EditorRouter) handlePreview(c *gin.Context) {
	if r.cfg.Preview == nil {
		respondErr(c, http.StatusNotFound, CodePreviewUnavailable, "未启用预览")
		return
	}
	var req previewRequest
	if !bindJSONBody(c, &req) {
		return
	}
	spec, err := newChallengeSpec(challengeSpecInput{
		Kind:       core.ChallengeType(strings.TrimSpace(req.Kind)),
		Tag:        req.Tag,
		Tags:       req.Tags,
		Match:      req.Match,
		Negate:     req.Negate,
		Dimension:  req.Dimension,
		Difficulty: req.Difficulty,
	})
	if err != nil {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	result, err := r.cfg.Preview.Generate(c.Param("id"), spec)
	if err != nil {
		if errors.Is(err, editor.ErrNotFound) || errors.Is(err, editor.ErrBadPath) {
			respondEditorErr(c, err)
			return
		}
		respondErr(c, http.StatusConflict, CodePreviewUnavailable, err.Error())
		return
	}
	respondOK(c, http.StatusOK, result)
}

// handleCompose 用 /grid/generate 的请求体在单个素材包上合成网格图；
// 参数错误回 400，素材不足以合成回 409。
func (r *EditorRouter) handleCompose(c *gin.Context) {
	if r.cfg.Preview == nil {
		respondErr(c, http.StatusNotFound, CodePreviewUnavailable, "未启用预览")
		return
	}
	body, err := readBodyLimited(c, 1<<20)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	var req core.GridImageGenerateRequest
	if err := json.Unmarshal(body, &req); err != nil {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, "请求体不是合法的合成参数："+err.Error())
		return
	}
	result, err := r.cfg.Preview.Compose(c.Param("id"), req)
	if err != nil {
		if errors.Is(err, editor.ErrNotFound) || errors.Is(err, editor.ErrBadPath) {
			respondEditorErr(c, err)
			return
		}
		if core.IsGridImageRequestError(err) {
			respondErr(c, http.StatusBadRequest, CodeBadRequest, err.Error())
			return
		}
		respondErr(c, http.StatusConflict, CodePreviewUnavailable, err.Error())
		return
	}
	respondOK(c, http.StatusOK, result)
}

func (r *EditorRouter) handlePreviewAsset(c *gin.Context) {
	if r.cfg.Preview == nil {
		respondErr(c, http.StatusNotFound, CodeNotFound, "预览图不存在")
		return
	}
	asset, ok := r.cfg.Preview.Asset(c.Param("key"))
	if !ok {
		respondErr(c, http.StatusNotFound, CodeNotFound, "预览图不存在或已过期")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, http.DetectContentType(asset.Bytes), asset.Bytes)
}

// ───────────────────────── 图片文件 ─────────────────────────

func (r *EditorRouter) handleUploadImage(c *gin.Context) {
	limit := r.cfg.MaxUploadBytes
	if limit <= 0 {
		limit = r.cfg.Store.MaxUploadBytes()
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+uploadOverhead)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) || strings.Contains(err.Error(), "request body too large") {
			respondErr(c, http.StatusRequestEntityTooLarge, CodePayloadTooLarge, "上传文件超过大小上限")
			return
		}
		respondErr(c, http.StatusBadRequest, CodeBadRequest, "缺少 file 字段或表单无效："+err.Error())
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, "读取上传文件失败："+err.Error())
		return
	}
	defer f.Close()

	info, err := r.cfg.Store.ImportImage(c.Param("id"), fileHeader.Filename, f)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusCreated, info)
}

func (r *EditorRouter) handleGetFile(c *gin.Context) {
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, "缺少 name 参数")
		return
	}
	width := 0
	if raw := strings.TrimSpace(c.Query("w")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			width = parsed
		}
	}
	if width > 0 {
		data, resized, err := r.cfg.Store.Thumbnail(c.Param("id"), name, width)
		if err != nil {
			respondEditorErr(c, err)
			return
		}
		c.Header("Cache-Control", "public, max-age=86400")
		if resized {
			c.Data(http.StatusOK, "image/webp", data)
			return
		}
		c.Data(http.StatusOK, http.DetectContentType(data), data)
		return
	}

	f, info, err := r.cfg.Store.OpenImage(c.Param("id"), name)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	defer f.Close()
	c.Header("Cache-Control", "no-cache")
	c.Header("ETag", fmt.Sprintf(`"%x-%x"`, info.ModTime().UnixNano(), info.Size()))
	http.ServeContent(c.Writer, c.Request, info.Name(), info.ModTime(), f)
}

func (r *EditorRouter) handleGetOriginal(c *gin.Context) {
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, "缺少 name 参数")
		return
	}
	original, err := r.cfg.Store.EnsureOriginal(c.Param("id"), name)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.File(original)
}

type cropRequest struct {
	Source  string `json:"source" doc:"源图片的文件名" required:"true"`
	Name    string `json:"name" doc:"裁剪后的文件名" required:"true"`
	X       int    `json:"x" doc:"裁剪框左上角横坐标，默认 0"`
	Y       int    `json:"y" doc:"裁剪框左上角纵坐标，默认 0"`
	Size    int    `json:"size" doc:"正方形裁剪框的边长，单位为像素" required:"true"`
	Quality int    `json:"quality" doc:"WebP 编码质量，取值为 1–100。省略或超出范围时沿用编辑器配置"`
}

type cropStateResult struct {
	Rect *editor.CropRect `json:"rect"`
}

type resetCropRequest struct {
	Name string `json:"name" doc:"要还原的文件名" required:"true"`
}

func (r *EditorRouter) handleCrop(c *gin.Context) {
	var req cropRequest
	if !bindJSONBody(c, &req) {
		return
	}
	source := strings.TrimSpace(req.Source)
	name := strings.TrimSpace(req.Name)
	if source == "" || name == "" {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, "缺少 source 或 name 字段")
		return
	}
	info, err := r.cfg.Store.Crop(c.Param("id"), source, name, req.X, req.Y, req.Size, req.Quality)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, info)
}

// handleGetCropState 返回某张图上次裁剪的区域；没有记录时 rect 为 null。
func (r *EditorRouter) handleGetCropState(c *gin.Context) {
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, "缺少 name 参数")
		return
	}
	rect, err := r.cfg.Store.CropState(c.Param("id"), name)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, cropStateResult{Rect: rect})
}

func (r *EditorRouter) handleResetCrop(c *gin.Context) {
	var req resetCropRequest
	if !bindJSONBody(c, &req) {
		return
	}
	info, err := r.cfg.Store.ResetCrop(c.Param("id"), req.Name)
	if err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, info)
}

func (r *EditorRouter) handleDeleteFile(c *gin.Context) {
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, "缺少 name 参数")
		return
	}
	if err := r.cfg.Store.DeleteFile(c.Param("id"), name); err != nil {
		respondEditorErr(c, err)
		return
	}
	respondOK(c, http.StatusOK, deleteResult{Deleted: name})
}

// ───────────────────────── 静态资源 / SPA ─────────────────────────

func (r *EditorRouter) handleStaticOrNotFound(c *gin.Context) {
	if strings.HasPrefix(c.Request.URL.Path, "/api/") || c.Request.URL.Path == "/api" {
		respondErr(c, http.StatusNotFound, CodeNotFound, "请求的资源不存在："+c.Request.URL.Path)
		return
	}
	if len(c.Request.Method) > 0 && c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		respondErr(c, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "不支持的请求方法："+c.Request.Method)
		return
	}
	if r.cfg.Assets == nil {
		c.String(http.StatusNotFound, "编辑器前端资源未打包")
		return
	}

	name := strings.TrimPrefix(path.Clean("/"+c.Request.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if data, ok := readAsset(r.cfg.Assets, name); ok {
		r.writeAsset(c, name, data)
		return
	}
	// 前端路由（如 /p/P1/tags）回 index.html，交给 vue-router 处理。
	if data, ok := readAsset(r.cfg.Assets, "index.html"); ok {
		r.writeAsset(c, "index.html", data)
		return
	}
	c.String(http.StatusNotFound, "编辑器前端资源未打包")
}

func (r *EditorRouter) writeAsset(c *gin.Context, name string, data []byte) {
	contentType := mime.TypeByExtension(filepath.Ext(name))
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	if strings.HasPrefix(name, "assets/") {
		// Vite 产物带内容哈希，可长缓存。
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		c.Header("Cache-Control", "no-cache")
	}
	c.Data(http.StatusOK, contentType, data)
}

// readAsset 从嵌入文件系统读取文件；目录会回退到其中的 index.html。
func readAsset(assets fs.FS, name string) ([]byte, bool) {
	if name == "" || name == "." || strings.HasSuffix(name, "/") {
		return nil, false
	}
	f, err := assets.Open(name)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return nil, false
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, false
	}
	return data, true
}

// readBodyLimited 读取请求体并限制大小。
func readBodyLimited(c *gin.Context, limit int64) ([]byte, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return nil, fmt.Errorf("%w：请求体超过 %d 字节", editor.ErrUploadTooLarge, limit)
		}
		return nil, fmt.Errorf("读取请求体失败：%w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, fmt.Errorf("%w：请求体为空", editor.ErrBadPath)
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("%w：请求体不是合法 JSON", editor.ErrBadPath)
	}
	return data, nil
}
