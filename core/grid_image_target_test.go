package core

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"moetcha/core/render"
)

// buildCharacterTestIndexer 构造带作品、角色与维度分组的索引：
// 星梦下 白雪 两张（发色与瞳色标签各不相同）、小雪 一张，月影下 阿月 一张，
// 另有两张未标注角色的白发与金发图片。
func buildCharacterTestIndexer(t *testing.T) *Indexer {
	t.Helper()
	dir := t.TempDir()
	type spec struct {
		id        string
		tags      []string
		work      string
		character string
		c         color.RGBA
	}
	specs := []spec{
		{id: "snow_01", tags: []string{"白发"}, work: "星梦", character: "白雪", c: color.RGBA{B: 250, A: 255}},
		{id: "snow_02", tags: []string{"黑发"}, work: "星梦", character: "小雪", c: color.RGBA{A: 255}},
		{id: "snow_03", tags: []string{"红瞳"}, work: "星梦", character: "白雪", c: color.RGBA{R: 250, B: 250, A: 255}},
		{id: "moon_01", tags: []string{"金发"}, work: "月影", character: "阿月", c: color.RGBA{R: 250, G: 220, A: 255}},
		{id: "misc_01", tags: []string{"白发"}, c: color.RGBA{B: 130, A: 255}},
		{id: "misc_02", tags: []string{"金发"}, c: color.RGBA{R: 130, G: 110, A: 255}},
	}
	grid := make([]GridImageMeta, 0, len(specs))
	for _, item := range specs {
		name := item.id + ".png"
		path := filepath.Join(dir, name)
		writeColorPNG(t, path, item.c)
		grid = append(grid, GridImageMeta{
			ID: item.id, File: name, Tags: item.tags, Work: item.work, Character: item.character,
			PackID: "chars", Path: path,
		})
	}
	idx, err := NewIndexer(&mockPackProvider{packs: []Pack{{
		ID:         "chars",
		PackName:   "character test",
		TagDefs:    map[string]TagDef{"白发": {Name: "白色头发"}},
		TagGroups:  map[string][]string{"发色": {"白发", "黑发", "金发"}},
		Grid:       &GridConfig{Size: 5, CorrectMin: 1, CorrectMax: 1},
		GridImages: grid,
	}}})
	if err != nil {
		t.Fatalf("NewIndexer: %v", err)
	}
	return idx
}

func writeColorPNG(t *testing.T, path string, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 16))
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			img.SetRGBA(x, y, c)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create image: %v", err)
	}
	if err := png.Encode(file, img); err != nil {
		file.Close()
		t.Fatalf("encode image: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close image: %v", err)
	}
}

func newGridImageService(idx *Indexer) (*Service, *MemoryAssetStore) {
	store := NewMemoryAssetStore()
	return &Service{
		Engine:     NewEngine(idx),
		AssetStore: store,
		Renderer:   &Renderer{Pipeline: render.NewPipeline()},
		TTL:        time.Minute,
		Difficulty: DiffEasy,
	}, store
}

func fillRequest(base GridImageGenerateRequest, customize func(*GridImageGenerateRequest)) GridImageGenerateRequest {
	customize(&base)
	return base
}

func TestGridImageCharacterAsTarget(t *testing.T) {
	service, _ := newGridImageService(buildCharacterTestIndexer(t))
	result, err := service.GenerateGridImage(GridImageGenerateRequest{
		Tag:          "白雪",
		ImageCount:   4,
		CorrectCount: 2,
		Shuffle:      boolPtr(false),
		Seed:         int64Ptr(3),
	}, VerifyContext{})
	if err != nil {
		t.Fatalf("GenerateGridImage: %v", err)
	}
	if result.Tag != "白雪" || !strings.Contains(result.Question, "白雪") {
		t.Fatalf("角色应作为目标出现在题面: %+v", result)
	}
	if !sameStringSet(result.CorrectImageIDs, []string{"chars:snow_01", "chars:snow_03"}) {
		t.Fatalf("正确图应为 白雪 所在的两张图, got %v", result.CorrectImageIDs)
	}
	for _, tile := range result.Tiles {
		if tile.Correct && (tile.Work != "星梦" || tile.Character != "白雪") {
			t.Errorf("图块应回传作品与角色: %+v", tile)
		}
	}
}

func TestGridImageMultiTarget(t *testing.T) {
	engine := NewEngine(buildCharacterTestIndexer(t))

	plan, err := engine.buildGridImagePlan(GridImageGenerateRequest{
		Tags:         []string{"白发", "金发", " "},
		ImageCount:   5,
		CorrectCount: 4,
		Seed:         int64Ptr(5),
	}, DiffEasy)
	if err != nil {
		t.Fatalf("any 匹配: %v", err)
	}
	// any：白发或金发共 4 张正确，干扰项只能来自 星梦 下另外两张。
	if len(plan.correctNumbers) != 4 {
		t.Fatalf("any 匹配正确数=%d, want 4", len(plan.correctNumbers))
	}
	for _, tile := range plan.tiles {
		if !tile.correct && tile.meta.Work != "星梦" {
			t.Errorf("any 匹配干扰图 %s 未命中目标却不在预期集合中", tile.meta.ID)
		}
	}
	if !strings.Contains(plan.question, "或") {
		t.Errorf("any 匹配题面应包含「或」, got %q", plan.question)
	}

	// all：白发且出自星梦的只有 snow_01。
	plan, err = engine.buildGridImagePlan(GridImageGenerateRequest{
		Tags:         []string{"白发", "星梦"},
		Match:        "all",
		ImageCount:   3,
		CorrectCount: 1,
		Seed:         int64Ptr(5),
	}, DiffEasy)
	if err != nil {
		t.Fatalf("all 匹配: %v", err)
	}
	if len(plan.correctNumbers) != 1 || plan.correctImageIDs[0] != "chars:snow_01" {
		t.Fatalf("all 匹配正确图应只有 snow_01, correct=%v", plan.correctImageIDs)
	}
	if !strings.Contains(plan.question, "且") {
		t.Errorf("all 匹配题面应包含「且」, got %q", plan.question)
	}

	cases := map[string]GridImageGenerateRequest{
		"tag 与 tags 互斥":      {Tag: "白发", Tags: []string{"金发"}},
		"match=all 需搭配 tags": {Tag: "白发", Match: "all"},
		"match 取值非法":         {Tags: []string{"白发", "金发"}, Match: "both"},
		"tags 超上限":           {Tags: []string{"a", "b", "c", "d", "e"}},
		"维度与目标互斥":            {Dimension: "发色", Tag: "白发"},
		"未知维度":               {Dimension: "瞳色"},
		"否定需要目标":             {Negate: true},
		"显式选图缺目标":            {ImageIDs: []string{"snow_01", "misc_01"}},
		"exclude 与显式选图同用":    {Tag: "阿月", ImageIDs: []string{"moon_01"}, ExcludeImageIDs: []string{"misc_02"}},
		"exclude 指向不存在的图片":   {ExcludeImageIDs: []string{"missing"}},
	}
	for name, req := range cases {
		if _, err := engine.buildGridImagePlan(req, DiffEasy); !IsGridImageRequestError(err) {
			t.Errorf("%s: 应返回请求错误, got %v", name, err)
		}
	}
}

func TestGridImageNegate(t *testing.T) {
	engine := NewEngine(buildCharacterTestIndexer(t))
	plan, err := engine.buildGridImagePlan(GridImageGenerateRequest{
		Tag:          "星梦",
		Negate:       true,
		ImageCount:   5,
		CorrectCount: 3,
		Seed:         int64Ptr(11),
	}, DiffEasy)
	if err != nil {
		t.Fatalf("buildGridImagePlan: %v", err)
	}
	if !strings.Contains(plan.question, "不是") {
		t.Errorf("否定题面应包含「不是」, got %q", plan.question)
	}
	correct, distractors := 0, 0
	for _, tile := range plan.tiles {
		matches := tile.meta.Work == "星梦"
		if tile.correct {
			correct++
			if matches {
				t.Errorf("否定题正确图 %s 不应属于 星梦", tile.meta.ID)
			}
		} else {
			distractors++
			if !matches {
				t.Errorf("否定题干扰图 %s 应属于 星梦", tile.meta.ID)
			}
		}
	}
	if correct != 3 || distractors != 2 {
		t.Errorf("5 图否定题应为 3 正确 2 干扰, got %d/%d", correct, distractors)
	}

	// 未指定 correct_count 时，正确数区间决定干扰项数量：1 张干扰 + 3 张正确。
	plan, err = engine.buildGridImagePlan(GridImageGenerateRequest{
		Tag:        "星梦",
		Negate:     true,
		ImageCount: 4,
		Seed:       int64Ptr(11),
	}, DiffEasy)
	if err != nil {
		t.Fatalf("buildGridImagePlan(negate 默认数量): %v", err)
	}
	if len(plan.correctNumbers) != 3 {
		t.Errorf("否定题默认应取 3 正确 1 干扰, correct=%v", plan.correctNumbers)
	}
}

func TestGridImageDimensionLimitsRandomTarget(t *testing.T) {
	engine := NewEngine(buildCharacterTestIndexer(t))
	for seed := int64(0); seed < 12; seed++ {
		plan, err := engine.buildGridImagePlan(GridImageGenerateRequest{
			Dimension:  "发色",
			ImageCount: 3,
			Seed:       int64Ptr(seed),
		}, DiffEasy)
		if err != nil {
			t.Fatalf("seed=%d: %v", seed, err)
		}
		if target := plan.target.targets[0]; target != "白发" && target != "黑发" && target != "金发" {
			t.Fatalf("seed=%d: 维度 发色 下随机目标=%q", seed, target)
		}
	}
}

func TestGridImageExcludeImageIDs(t *testing.T) {
	engine := NewEngine(buildCharacterTestIndexer(t))
	plan, err := engine.buildGridImagePlan(GridImageGenerateRequest{
		Tag:             "白雪",
		CorrectCount:    1,
		ImageCount:      4,
		ExcludeImageIDs: []string{"snow_03"},
		Seed:            int64Ptr(21),
	}, DiffEasy)
	if err != nil {
		t.Fatalf("buildGridImagePlan: %v", err)
	}
	if len(plan.correctNumbers) != 1 || plan.correctImageIDs[0] != "chars:snow_01" {
		t.Fatalf("排除 snow_03 后正确图应为 snow_01, got %v", plan.correctImageIDs)
	}
	for _, tile := range plan.tiles {
		if tile.meta.ID == "snow_03" {
			t.Errorf("被排除的图片不应出现在结果中")
		}
	}

	_, err = engine.buildGridImagePlan(GridImageGenerateRequest{
		Tag:             "阿月",
		ExcludeImageIDs: []string{"moon_01"},
		Seed:            int64Ptr(21),
	}, DiffEasy)
	if !IsGridImageRequestError(err) {
		t.Fatalf("排除全部正确候选应返回请求错误, got %v", err)
	}
}

func TestGridImageTargetInferredFromCorrectImages(t *testing.T) {
	engine := NewEngine(buildCharacterTestIndexer(t))
	plan, err := engine.buildGridImagePlan(GridImageGenerateRequest{
		CorrectImageIDs: []string{"snow_01", "snow_03"},
		ImageCount:      4,
		Shuffle:         boolPtr(false),
		Seed:            int64Ptr(31),
	}, DiffEasy)
	if err != nil {
		t.Fatalf("buildGridImagePlan: %v", err)
	}
	// 两张图没有共同标签，共同角色 白雪 优先于共同作品 星梦。
	if plan.target.targets[0] != "白雪" || len(plan.correctNumbers) != 2 {
		t.Fatalf("应由正确图片推导目标 白雪, got %v correct=%v", plan.target.targets, plan.correctNumbers)
	}

	// 有共同标签时标签优先于角色与作品。
	plan, err = engine.buildGridImagePlan(GridImageGenerateRequest{
		CorrectImageIDs: []string{"snow_01", "misc_01"},
		ImageCount:      3,
		Seed:            int64Ptr(31),
	}, DiffEasy)
	if err != nil {
		t.Fatalf("buildGridImagePlan: %v", err)
	}
	if plan.target.targets[0] != "白发" {
		t.Fatalf("共同标签应优先作为推导目标, got %v", plan.target.targets)
	}
}

func TestGridImageOutputFormats(t *testing.T) {
	idx, _ := buildGridImageTestIndexer(t)
	base := GridImageGenerateRequest{
		Tag: "猫", ImageCount: 4, CorrectCount: 2, Rows: 2, Columns: 2,
		TileWidth: 24, TileHeight: 24, Gap: 4, Padding: 4,
		ApplyRenderer: boolPtr(false), Seed: int64Ptr(9),
	}

	pngService, pngStore := newGridImageService(idx)
	result, err := pngService.GenerateGridImage(fillRequest(base, func(r *GridImageGenerateRequest) {
		r.Format = "PNG"
	}), VerifyContext{})
	if err != nil {
		t.Fatalf("png: %v", err)
	}
	asset, ok := pngStore.Get(result.AssetKey)
	if !ok || result.ContentType != "image/png" || !bytes.HasPrefix(asset.Bytes, []byte("\x89PNG")) {
		t.Fatalf("png 输出异常: type=%q", result.ContentType)
	}
	decoded, err := png.Decode(bytes.NewReader(asset.Bytes))
	if err != nil {
		t.Fatalf("png 无法解码: %v", err)
	}
	if decoded.Bounds().Dx() != result.Width {
		t.Fatalf("png 宽度=%d, want %d", decoded.Bounds().Dx(), result.Width)
	}

	jpegService, jpegStore := newGridImageService(idx)
	result, err = jpegService.GenerateGridImage(fillRequest(base, func(r *GridImageGenerateRequest) {
		r.Format = "jpeg"
		r.Background = "transparent"
	}), VerifyContext{})
	if err != nil {
		t.Fatalf("jpeg: %v", err)
	}
	asset, ok = jpegStore.Get(result.AssetKey)
	if !ok || result.ContentType != "image/jpeg" || !bytes.HasPrefix(asset.Bytes, []byte{0xFF, 0xD8}) {
		t.Fatalf("jpeg 输出异常: type=%q", result.ContentType)
	}
	decoded, err = jpeg.Decode(bytes.NewReader(asset.Bytes))
	if err != nil {
		t.Fatalf("jpeg 无法解码: %v", err)
	}
	// jpeg 没有透明通道：透明背景应落到白色底上，而不是黑色。
	if r, g, b, _ := decoded.At(0, 0).RGBA(); r < 0xe000 || g < 0xe000 || b < 0xe000 {
		t.Fatalf("jpeg 透明背景应合成为白色, corner=(%d,%d,%d)", r>>8, g>>8, b>>8)
	}

	badService, _ := newGridImageService(idx)
	_, err = badService.GenerateGridImage(fillRequest(base, func(r *GridImageGenerateRequest) {
		r.Format = "gif"
	}), VerifyContext{})
	if !IsGridImageRequestError(err) {
		t.Fatalf("未知 format 应返回请求错误, got %v", err)
	}
}

func TestGridImageTileRadius(t *testing.T) {
	idx, _ := buildGridImageTestIndexer(t)
	// 关闭打乱与编号：左上图块固定为红色的正确图，像素断言不受编号徽标遮挡。
	base := GridImageGenerateRequest{
		Tag: "猫", ImageCount: 4, CorrectCount: 2, Rows: 2, Columns: 2,
		TileWidth: 40, TileHeight: 40, Background: "#ffffff",
		ApplyRenderer: boolPtr(false), Shuffle: boolPtr(false), ShowLabels: boolPtr(false), Seed: int64Ptr(9),
	}
	service, store := newGridImageService(idx)
	result, err := service.GenerateGridImage(fillRequest(base, func(r *GridImageGenerateRequest) {
		r.TileRadius = 8
	}), VerifyContext{})
	if err != nil {
		t.Fatalf("GenerateGridImage: %v", err)
	}
	if result.TileRadius != 8 {
		t.Fatalf("结果应回传 tile_radius, got %d", result.TileRadius)
	}
	asset, _ := store.Get(result.AssetKey)
	decoded, err := render.LoadImage(writeTempFile(t, asset.Bytes, ".webp"))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if r, g, b, a := decoded.At(0, 0).RGBA(); r < 0xe000 || g < 0xe000 || b < 0xe000 || a != 0xffff {
		t.Fatalf("圆角外应为白色背景, corner=(%d,%d,%d,%d)", r>>8, g>>8, b>>8, a>>8)
	}
	if r, g, _, _ := decoded.At(20, 2).RGBA(); r < 0x4000 || g > 0x8000 {
		t.Fatalf("圆角以外的上边缘应露出源图, edge=(%d,%d)", r>>8, g>>8)
	}
	if r, _, _, _ := decoded.At(20, 20).RGBA(); r < 0x4000 {
		t.Fatalf("图块中心应为红色源图, center red=%d", r>>8)
	}

	engine := NewEngine(idx)
	for _, radius := range []int{-1, 21, 300} {
		_, err := engine.buildGridImagePlan(fillRequest(base, func(r *GridImageGenerateRequest) {
			r.TileRadius = radius
		}), DiffEasy)
		if !IsGridImageRequestError(err) {
			t.Errorf("tile_radius=%d 应返回请求错误, got %v", radius, err)
		}
	}
}

func writeTempFile(t *testing.T, data []byte, ext string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "image"+ext)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write image: %v", err)
	}
	return path
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, item := range a {
		set[item] = struct{}{}
	}
	for _, item := range b {
		if _, ok := set[item]; !ok {
			return false
		}
	}
	return true
}
