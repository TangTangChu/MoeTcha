package http

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"moetcha/core"
	"moetcha/editor"
)

type editorTestServer struct {
	router *EditorRouter
	store  *editor.Store
}

func newEditorTestServer(t *testing.T, token string, maxUpload int64) *editorTestServer {
	t.Helper()
	store, err := editor.NewStore(editor.Options{
		Root:           t.TempDir(),
		ThumbDir:       t.TempDir(),
		MaxUploadBytes: maxUpload,
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	assets := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html>editor</html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log(1)")},
	}
	router := NewEditorRouter(EditorRouterConfig{
		Store:          store,
		Assets:         assets,
		Token:          token,
		Version:        "test",
		Difficulty:     "easy",
		MaxUploadBytes: maxUpload,
	})
	return &editorTestServer{router: router, store: store}
}

func (s *editorTestServer) do(t *testing.T, method, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	s.router.Engine.ServeHTTP(rec, req)
	return rec
}

func (s *editorTestServer) json(t *testing.T, method, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
	}
	return s.do(t, method, path, body, map[string]string{"Content-Type": "application/json"})
}

func TestEditorServesSPAAndAssets(t *testing.T) {
	srv := newEditorTestServer(t, "", 0)

	index := srv.do(t, http.MethodGet, "/", nil, nil)
	if index.Code != http.StatusOK || !strings.Contains(index.Body.String(), "<html>editor</html>") {
		t.Fatalf("index: %d %s", index.Code, index.Body.String())
	}
	if got := index.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("index Cache-Control=%q", got)
	}

	deep := srv.do(t, http.MethodGet, "/p/demo/tags", nil, nil)
	if deep.Code != http.StatusOK || !strings.Contains(deep.Body.String(), "<html>editor</html>") {
		t.Fatalf("深链接应回 index.html：%d", deep.Code)
	}

	asset := srv.do(t, http.MethodGet, "/assets/app.js", nil, nil)
	if asset.Code != http.StatusOK {
		t.Fatalf("asset: %d", asset.Code)
	}
	if got := asset.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Errorf("asset Cache-Control=%q", got)
	}

	missing := srv.do(t, http.MethodGet, "/api/not-exist", nil, nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("未知 API 应 404，实际 %d", missing.Code)
	}
	var envelope apiResponse
	if err := json.Unmarshal(missing.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if envelope.OK || envelope.Error == nil || envelope.Error.Code != CodeNotFound {
		t.Fatalf("envelope=%+v", envelope)
	}
}

func TestEditorTokenAuthAndCookie(t *testing.T) {
	srv := newEditorTestServer(t, "s3cret", 0)

	unauthorized := srv.do(t, http.MethodGet, "/api/overview", nil, nil)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("缺少令牌应 401，实际 %d", unauthorized.Code)
	}

	authorized := srv.do(t, http.MethodGet, "/api/overview", nil, map[string]string{"X-Editor-Token": "s3cret"})
	if authorized.Code != http.StatusOK {
		t.Fatalf("带令牌应 200，实际 %d %s", authorized.Code, authorized.Body.String())
	}
	cookie := authorized.Header().Get("Set-Cookie")
	if cookie == "" {
		t.Fatalf("应种下编辑器令牌 cookie")
	}

	// 浏览器加载 <img> 不会带自定义头，因此图片端点必须能靠 cookie 通过鉴权。
	cookieOnly := srv.do(t, http.MethodGet, "/api/packs", nil, map[string]string{"Cookie": cookie})
	if cookieOnly.Code != http.StatusOK {
		t.Fatalf("cookie 鉴权应 200，实际 %d", cookieOnly.Code)
	}

	wrong := srv.do(t, http.MethodGet, "/api/overview", nil, map[string]string{"X-Editor-Token": "nope"})
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("错误令牌应 401，实际 %d", wrong.Code)
	}
}

func TestEditorPackLifecycle(t *testing.T) {
	srv := newEditorTestServer(t, "", 0)

	created := srv.json(t, http.MethodPost, "/api/packs", map[string]string{"id": "demo"})
	if created.Code != http.StatusCreated {
		t.Fatalf("创建失败：%d %s", created.Code, created.Body.String())
	}

	duplicated := srv.json(t, http.MethodPost, "/api/packs", map[string]string{"id": "demo"})
	if duplicated.Code != http.StatusConflict {
		t.Fatalf("重复创建应 409，实际 %d", duplicated.Code)
	}

	list := srv.json(t, http.MethodGet, "/api/packs", nil)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"demo"`) {
		t.Fatalf("列表异常：%d %s", list.Code, list.Body.String())
	}

	invalid := map[string]any{
		"pack_name":    "坏包",
		"tag_defs":     map[string]any{},
		"grid_images":  []map[string]any{{"file": "missing.webp", "tags": []string{"a"}}},
		"click_images": []any{},
	}
	rejected := srv.json(t, http.MethodPut, "/api/packs/demo/meta", invalid)
	if rejected.Code != http.StatusUnprocessableEntity {
		t.Fatalf("校验失败应 422，实际 %d %s", rejected.Code, rejected.Body.String())
	}
	var envelope struct {
		OK    bool `json:"ok"`
		Error struct {
			Code    string           `json:"code"`
			Details []map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rejected.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if envelope.Error.Code != CodeValidationFailed || len(envelope.Error.Details) == 0 {
		t.Fatalf("应带问题明细：%+v", envelope)
	}

	valid := map[string]any{
		"pack_name":    "演示",
		"tag_defs":     map[string]any{"a": map[string]any{"name": "a", "similar": []string{}}},
		"grid":         map[string]any{"size": 4, "correct_min": 2, "correct_max": 2, "question": "请选出所有「{tag}」"},
		"click":        map[string]any{"question": "请点击图中{count}「{tag}」", "count": 0},
		"grid_images":  []any{},
		"click_images": []any{},
	}
	saved := srv.json(t, http.MethodPut, "/api/packs/demo/meta", valid)
	if saved.Code != http.StatusOK {
		t.Fatalf("保存失败：%d %s", saved.Code, saved.Body.String())
	}

	inspect := srv.json(t, http.MethodPost, "/api/packs/demo/inspect", nil)
	if inspect.Code != http.StatusOK || !strings.Contains(inspect.Body.String(), `"loadable":true`) {
		t.Fatalf("体检应通过：%d %s", inspect.Code, inspect.Body.String())
	}

	deleted := srv.json(t, http.MethodDelete, "/api/packs/demo", nil)
	if deleted.Code != http.StatusOK {
		t.Fatalf("删除失败：%d %s", deleted.Code, deleted.Body.String())
	}
}

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func uploadFile(t *testing.T, srv *editorTestServer, packID, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", name)
	if err != nil {
		t.Fatalf("multipart: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("write part: %v", err)
	}
	writer.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/packs/"+packID+"/images", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.router.Engine.ServeHTTP(rec, req)
	return rec
}

func TestEditorUploadCropThumbnailAndDelete(t *testing.T) {
	srv := newEditorTestServer(t, "", 0)
	srv.json(t, http.MethodPost, "/api/packs", map[string]string{"id": "demo"})

	uploaded := uploadFile(t, srv, "demo", "角色 1.png", pngBytes(t, 64, 48))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("上传失败：%d %s", uploaded.Code, uploaded.Body.String())
	}
	var uploadEnvelope struct {
		Data editor.ImageFile `json:"data"`
	}
	if err := json.Unmarshal(uploaded.Body.Bytes(), &uploadEnvelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	name := uploadEnvelope.Data.Name
	if name != "角色_1.webp" {
		t.Fatalf("文件名=%q", name)
	}

	meta := map[string]any{
		"pack_name":    "演示",
		"tag_defs":     map[string]any{"a": map[string]any{"name": "a", "similar": []string{}}},
		"grid":         map[string]any{"size": 4, "correct_min": 2, "correct_max": 2, "question": "「{tag}」"},
		"click":        map[string]any{"question": "{tag}", "count": 0},
		"grid_images":  []map[string]any{{"file": name, "tags": []string{"a"}}},
		"click_images": []any{},
	}
	if rec := srv.json(t, http.MethodPut, "/api/packs/demo/meta", meta); rec.Code != http.StatusOK {
		t.Fatalf("保存失败：%d %s", rec.Code, rec.Body.String())
	}

	thumb := srv.do(t, http.MethodGet, "/api/packs/demo/file?name="+name+"&w=32", nil, nil)
	if thumb.Code != http.StatusOK || thumb.Header().Get("Content-Type") != "image/webp" {
		t.Fatalf("缩略图：%d %s", thumb.Code, thumb.Header().Get("Content-Type"))
	}

	full := srv.do(t, http.MethodGet, "/api/packs/demo/file?name="+name, nil, nil)
	if full.Code != http.StatusOK {
		t.Fatalf("原图：%d", full.Code)
	}
	if full.Header().Get("ETag") == "" {
		t.Errorf("原图应带 ETag")
	}

	original := srv.do(t, http.MethodGet, "/api/packs/demo/original?name="+name, nil, nil)
	if original.Code != http.StatusOK {
		t.Fatalf("取景原图：%d %s", original.Code, original.Body.String())
	}

	cropped := srv.json(t, http.MethodPost, "/api/packs/demo/crop", map[string]any{
		"source": name, "name": name, "x": 4, "y": 4, "size": 20,
	})
	if cropped.Code != http.StatusOK || !strings.Contains(cropped.Body.String(), `"width":20`) {
		t.Fatalf("裁剪：%d %s", cropped.Code, cropped.Body.String())
	}

	derived := srv.json(t, http.MethodPost, "/api/packs/demo/crop", map[string]any{
		"source": name, "name": "tile.webp", "x": 0, "y": 0, "size": 12,
	})
	if derived.Code != http.StatusOK || !strings.Contains(derived.Body.String(), `"width":12`) {
		t.Fatalf("派生裁剪：%d %s", derived.Code, derived.Body.String())
	}

	derivedState := srv.do(t, http.MethodGet, "/api/packs/demo/crop?name=tile.webp", nil, nil)
	if derivedState.Code != http.StatusOK || !strings.Contains(derivedState.Body.String(), `"rect":null`) {
		t.Fatalf("派生文件不应有裁剪记录：%d %s", derivedState.Code, derivedState.Body.String())
	}

	missingSource := srv.json(t, http.MethodPost, "/api/packs/demo/crop", map[string]any{
		"name": name, "x": 0, "y": 0, "size": 8,
	})
	if missingSource.Code != http.StatusBadRequest {
		t.Fatalf("缺少 source 应 400，实际 %d %s", missingSource.Code, missingSource.Body.String())
	}

	reset := srv.json(t, http.MethodPost, "/api/packs/demo/crop/reset", map[string]any{"name": name})
	if reset.Code != http.StatusOK {
		t.Fatalf("还原：%d %s", reset.Code, reset.Body.String())
	}

	inUse := srv.do(t, http.MethodDelete, "/api/packs/demo/file?name="+name, nil, nil)
	if inUse.Code != http.StatusConflict {
		t.Fatalf("被引用时应 409，实际 %d", inUse.Code)
	}

	traversal := srv.do(t, http.MethodGet, "/api/packs/demo/file?name=..%2Fmeta.json", nil, nil)
	if traversal.Code != http.StatusBadRequest {
		t.Fatalf("路径穿越应 400，实际 %d", traversal.Code)
	}
}

func TestEditorUploadTooLarge(t *testing.T) {
	srv := newEditorTestServer(t, "", 64)
	srv.json(t, http.MethodPost, "/api/packs", map[string]string{"id": "demo"})
	rec := uploadFile(t, srv, "demo", "big.png", pngBytes(t, 64, 64))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("超大上传应 413，实际 %d %s", rec.Code, rec.Body.String())
	}
}

// TestEditorPreviewAndCompose 验证题目预览接受完整出题约束、网格合成走预览图路由。
func TestEditorPreviewAndCompose(t *testing.T) {
	store, err := editor.NewStore(editor.Options{Root: t.TempDir(), ThumbDir: t.TempDir()})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	srv := &editorTestServer{
		router: NewEditorRouter(EditorRouterConfig{
			Store:      store,
			Preview:    editor.NewPreview(store, editor.PreviewConfig{TTL: time.Minute, Difficulty: core.DiffEasy}),
			Version:    "test",
			Difficulty: "easy",
		}),
		store: store,
	}
	srv.json(t, http.MethodPost, "/api/packs", map[string]string{"id": "demo"})

	upload := func(name string) string {
		rec := uploadFile(t, srv, "demo", name, pngBytes(t, 48, 48))
		if rec.Code != http.StatusCreated {
			t.Fatalf("上传 %s 失败：%d %s", name, rec.Code, rec.Body.String())
		}
		var envelope struct {
			Data editor.ImageFile `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		return envelope.Data.Name
	}
	gridImages := []map[string]any{
		{"file": upload("a1.png"), "tags": []string{"a"}, "work": "星梦", "character": "白雪"},
		{"file": upload("a2.png"), "tags": []string{"a"}},
		{"file": upload("b1.png"), "tags": []string{"b"}},
		{"file": upload("b2.png"), "tags": []string{"b"}},
		{"file": upload("c1.png"), "tags": []string{"c"}},
	}
	meta := map[string]any{
		"pack_name":   "演示",
		"tag_defs":    map[string]any{"a": map[string]any{"name": "a"}, "b": map[string]any{"name": "b"}},
		"tag_groups":  map[string]any{"类别": []string{"a", "b"}},
		"grid":        map[string]any{"size": 4, "correct_min": 2, "correct_max": 2},
		"grid_images": gridImages,
	}
	if rec := srv.json(t, http.MethodPut, "/api/packs/demo/meta", meta); rec.Code != http.StatusOK {
		t.Fatalf("保存失败：%d %s", rec.Code, rec.Body.String())
	}

	previewOK := func(body any, want string) {
		t.Helper()
		rec := srv.json(t, http.MethodPost, "/api/packs/demo/preview", body)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("preview %+v：%d %s", body, rec.Code, rec.Body.String())
		}
	}
	previewOK(map[string]any{"kind": "grid", "tag": "白雪"}, `"tag":"白雪"`)
	previewOK(map[string]any{"kind": "grid", "tag": "a", "negate": true}, "不是")
	previewOK(map[string]any{"kind": "grid", "tags": []string{"a", "b"}, "match": "any"}, "或")
	previewOK(map[string]any{"kind": "grid", "dimension": "类别"}, `"type":"grid"`)

	for name, body := range map[string]map[string]any{
		"维度与目标互斥":       {"kind": "grid", "tag": "a", "dimension": "类别"},
		"click 不支持 all": {"kind": "click", "tags": []string{"a", "b"}, "match": "all"},
		"未知难度":          {"kind": "grid", "difficulty": "insane"},
	} {
		if rec := srv.json(t, http.MethodPost, "/api/packs/demo/preview", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s 应 400，实际 %d %s", name, rec.Code, rec.Body.String())
		}
	}

	composed := srv.json(t, http.MethodPost, "/api/packs/demo/compose", map[string]any{
		"tag": "b", "image_count": 4, "correct_count": 2,
		"rows": 2, "columns": 2, "tile_width": 32, "tile_height": 32, "format": "png", "seed": 3,
	})
	if composed.Code != http.StatusOK {
		t.Fatalf("compose：%d %s", composed.Code, composed.Body.String())
	}
	var composeEnvelope struct {
		Data core.GridImageGenerateResult `json:"data"`
	}
	if err := json.Unmarshal(composed.Body.Bytes(), &composeEnvelope); err != nil {
		t.Fatalf("unmarshal compose: %v", err)
	}
	result := composeEnvelope.Data
	if result.ContentType != "image/png" || !strings.HasPrefix(result.AssetURL, "/api/preview/asset/") {
		t.Fatalf("合成结果异常：%+v", result)
	}
	asset := srv.do(t, http.MethodGet, result.AssetURL, nil, nil)
	if asset.Code != http.StatusOK || !strings.HasPrefix(asset.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("取回合成图：%d %s", asset.Code, asset.Header().Get("Content-Type"))
	}

	for name, body := range map[string]map[string]any{
		"未知目标":  {"tag": "nope"},
		"未知维度":  {"dimension": "nope"},
		"格式不支持": {"tag": "a", "format": "gif"},
	} {
		if rec := srv.json(t, http.MethodPost, "/api/packs/demo/compose", body); rec.Code != http.StatusBadRequest {
			t.Errorf("compose %s 应 400，实际 %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

// 线上服务绝不能带上编辑器端点：serve 与 editor 是两个独立进程。
func TestServeRouterHasNoEditorEndpoints(t *testing.T) {
	router := NewRouter(nil, nil, RouterConfig{})
	for _, path := range []string{"/api/packs", "/api/overview", "/editor/", "/p/x/tags"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.Engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s 在 serve 上应为 404，实际 %d", path, rec.Code)
		}
	}
}
