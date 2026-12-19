package editor

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"moetcha/core"
)

// buildPreviewPack 造一个能出两种题、带作品与角色标注的素材包。
func buildPreviewPack(t *testing.T) *Store {
	t.Helper()
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}

	importOne := func(name string, width, height int) string {
		source := filepath.Join(t.TempDir(), name)
		writePNG(t, source, width, height)
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		info, err := store.ImportImage("demo", name, bytes.NewReader(data))
		if err != nil {
			t.Fatalf("ImportImage %s: %v", name, err)
		}
		return info.Name
	}

	// 8 张 Grid 图：a、b 各 3 张，c 2 张；前三张标注作品与角色，供角色与作品出题使用。
	grid := make([]core.GridImageMeta, 0, 8)
	works := []string{"星梦", "星梦", "月影", "", "", "", "", ""}
	characters := []string{"白雪", "小雪", "阿月", "", "", "", "", ""}
	for i := 0; i < 8; i++ {
		tag := "c"
		if i < 3 {
			tag = "a"
		} else if i < 6 {
			tag = "b"
		}
		file := importOne(string(rune('g'+i))+".png", 48, 48)
		grid = append(grid, core.GridImageMeta{File: file, Tags: []string{tag}, Work: works[i], Character: characters[i]})
	}
	clickFile := importOne("c.png", 64, 64)

	meta := DefaultMeta("demo")
	meta.TagDefs["a"] = tagDef("a")
	meta.TagDefs["b"] = tagDef("b")
	meta.TagDefs["c"] = tagDef("c")
	meta.Grid = &core.GridConfig{Size: 4, CorrectMin: 2, CorrectMax: 2, Question: "请选出所有「{tag}」"}
	meta.Click = &core.ClickConfig{Question: "请点击图中{count}「{tag}」", Count: 0}
	meta.GridImages = grid
	meta.ClickImages = []core.ClickImageMeta{{
		File: clickFile,
		Regions: []core.Region{
			{Tag: "a", X: 4, Y: 4, Width: 20, Height: 20},
			{Tag: "a", X: 30, Y: 30, Width: 20, Height: 20},
		},
	}}
	raw, err := marshalMeta(meta, nil)
	if err != nil {
		t.Fatalf("marshalMeta: %v", err)
	}
	if _, err := store.SaveMeta("demo", raw); err != nil {
		t.Fatalf("SaveMeta: %v", err)
	}
	return store
}

func newTestPreview(t *testing.T, store *Store) *Preview {
	t.Helper()
	return NewPreview(store, PreviewConfig{
		TTL:         time.Minute,
		Difficulty:  core.DiffEasy,
		MaxAttempts: 2,
	})
}

func TestPreviewGrid(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	result, err := preview.Generate("demo", core.ChallengeSpec{Kind: core.ChallengeGrid})
	if err != nil {
		t.Fatalf("Generate grid: %v", err)
	}
	if result.Type != "grid" || result.Grid == nil {
		t.Fatalf("result=%+v", result)
	}
	if len(result.Grid.Images) != 4 {
		t.Fatalf("应出 4 格，实际 %d", len(result.Grid.Images))
	}
	// 正确数取自 pack 的 [2, 2]，但只标注了单个角色或单张图的目标只有 1 张可用。
	marked := 0
	for _, image := range result.Grid.Images {
		if image.Correct {
			marked++
		}
		if _, ok := preview.Asset(image.AssetKey); !ok {
			t.Fatalf("预览图资产缺失：%s", image.AssetKey)
		}
	}
	if marked < 1 || marked > 2 || marked != len(result.Grid.CorrectNumbers) {
		t.Fatalf("答案数量应在 1~2 且与图片标记一致，实际 %v", result.Grid.CorrectNumbers)
	}
}

func TestPreviewGridWithTagAndDifficulty(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	result, err := preview.Generate("demo", core.ChallengeSpec{Kind: core.ChallengeGrid, Tag: "b", Difficulty: core.DiffHard})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if result.Tag != "b" {
		t.Fatalf("tag=%q，期望 b", result.Tag)
	}
}

func TestPreviewRejectsUnknownDifficulty(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)
	if _, err := preview.Generate("demo", core.ChallengeSpec{Kind: core.ChallengeGrid, Difficulty: core.Difficulty("insane")}); err == nil {
		t.Fatalf("未知难度应报错")
	}
}

func TestPreviewClick(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	result, err := preview.Generate("demo", core.ChallengeSpec{Kind: core.ChallengeClick})
	if err != nil {
		t.Fatalf("Generate click: %v", err)
	}
	if result.Click == nil {
		t.Fatalf("result=%+v", result)
	}
	if result.Click.Required < 1 || len(result.Click.Regions) != 2 {
		t.Fatalf("click=%+v", result.Click)
	}
	if _, ok := preview.Asset(result.Click.AssetKey); !ok {
		t.Fatalf("预览图资产缺失")
	}
}

func TestPreviewRejectsUnknownKind(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)
	if _, err := preview.Generate("demo", core.ChallengeSpec{Kind: core.ChallengeType("video")}); err == nil {
		t.Fatalf("未知类型应报错")
	}
}

func TestPreviewEmptyPackFails(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("empty"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	preview := newTestPreview(t, store)
	if _, err := preview.Generate("empty", core.ChallengeSpec{Kind: core.ChallengeGrid}); err == nil {
		t.Fatalf("空素材包应无法生成题目")
	}
}

func TestPreviewRandomKindWithTag(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	// 标签 a 同时存在于 Grid 与 Click：随机题型应能出两种题。
	seen := map[string]bool{}
	for i := 0; i < 30; i++ {
		result, err := preview.Generate("demo", core.ChallengeSpec{Kind: core.ChallengeRandom, Tag: "a"})
		if err != nil {
			t.Fatalf("Generate random: %v", err)
		}
		seen[result.Type] = true
		switch {
		case result.Grid != nil:
			for _, image := range result.Grid.Images {
				if image.File == "" {
					t.Fatal("grid tile 缺少源图文件名")
				}
			}
		case result.Click != nil:
			if result.Click.File == "" {
				t.Fatal("click 缺少源图文件名")
			}
		default:
			t.Fatalf("result=%+v", result)
		}
	}
	if !seen["grid"] || !seen["click"] {
		t.Errorf("随机题型应覆盖两种类型，实际 %v", seen)
	}
}

// TestPreviewCharacterAndWorkTargets 验证角色与作品都能作为预览的出题目标，
// 且随机题型只落到 Grid 侧。
func TestPreviewCharacterAndWorkTargets(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	cases := []struct {
		name    string
		spec    core.ChallengeSpec
		wantTag string
	}{
		{"角色", core.ChallengeSpec{Kind: core.ChallengeRandom, Character: "白雪"}, "白雪"},
		{"作品", core.ChallengeSpec{Kind: core.ChallengeRandom, Work: "星梦"}, "星梦"},
	}
	for _, tc := range cases {
		result, err := preview.Generate("demo", tc.spec)
		if err != nil {
			t.Fatalf("%s 出题: %v", tc.name, err)
		}
		if result.Type != "grid" || result.Tag != tc.wantTag || result.Grid == nil {
			t.Fatalf("%s 出题结果异常：%+v", tc.name, result)
		}
	}

	if _, err := preview.Generate("demo", core.ChallengeSpec{Kind: core.ChallengeGrid, Character: "不存在"}); err == nil {
		t.Fatalf("未知角色应无法出题")
	}
}

// TestPreviewNegateAndComposite 验证否定题与复合题的预览答案：
// 否定题的正确图不命中目标，复合 any 题的正确图命中任一目标。
func TestPreviewNegateAndComposite(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	data, err := store.Load("demo")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	tagsByFile := make(map[string]string, len(data.Meta.GridImages))
	for _, img := range data.Meta.GridImages {
		tagsByFile[img.File] = img.Tags[0]
	}

	result, err := preview.Generate("demo", core.ChallengeSpec{Kind: core.ChallengeGrid, Tag: "a", Negate: true})
	if err != nil {
		t.Fatalf("否定题: %v", err)
	}
	if !strings.Contains(result.Question, "不是") {
		t.Fatalf("否定题面应包含「不是」, got %q", result.Question)
	}
	for _, image := range result.Grid.Images {
		if image.Correct != (tagsByFile[image.File] != "a") {
			t.Errorf("否定题图片 %s 正确=%v，与是否命中 a 不一致", image.File, image.Correct)
		}
	}

	result, err = preview.Generate("demo", core.ChallengeSpec{
		Kind: core.ChallengeGrid, Tags: []string{"a", "b"},
	})
	if err != nil {
		t.Fatalf("复合题: %v", err)
	}
	if !strings.Contains(result.Question, "或") {
		t.Fatalf("复合题面应包含「或」, got %q", result.Question)
	}
	for _, image := range result.Grid.Images {
		if image.Correct != (tagsByFile[image.File] != "c") {
			t.Errorf("复合题图片 %s 正确=%v，与是否命中 a/b 不一致", image.File, image.Correct)
		}
	}
}

func TestPreviewCompose(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)
	seed := int64(7)

	result, err := preview.Compose("demo", core.GridImageGenerateRequest{
		Tag: "白雪", ImageCount: 4, CorrectCount: 1, Rows: 2, Columns: 2,
		TileWidth: 32, TileHeight: 32, Seed: &seed,
	})
	if err != nil {
		t.Fatalf("Compose: %v", err)
	}
	if result.ContentType != "image/webp" || result.Format != "webp" || len(result.Tiles) != 4 {
		t.Fatalf("合成结果异常：%+v", result)
	}
	if len(result.CorrectImageIDs) != 1 || result.CorrectImageIDs[0] != "demo:g" {
		t.Fatalf("正确图应为 白雪 所在的 g.png, got %v", result.CorrectImageIDs)
	}
	if result.AssetURL != "/api/preview/asset/"+result.AssetKey {
		t.Fatalf("asset_url 应指向预览图路由, got %q", result.AssetURL)
	}
	asset, ok := preview.Asset(result.AssetKey)
	if !ok || !bytes.HasPrefix(asset.Bytes, []byte("RIFF")) {
		t.Fatalf("合成图资产缺失或不是 WebP")
	}

	result, err = preview.Compose("demo", core.GridImageGenerateRequest{
		Tag: "a", ImageCount: 4, CorrectCount: 2, Format: "png",
		TileWidth: 32, TileHeight: 32, TileRadius: 6, Seed: &seed,
	})
	if err != nil {
		t.Fatalf("Compose png: %v", err)
	}
	if asset, ok := preview.Asset(result.AssetKey); !ok || result.ContentType != "image/png" || !bytes.HasPrefix(asset.Bytes, []byte("\x89PNG")) {
		t.Fatalf("png 合成结果异常：type=%q", result.ContentType)
	}
	for _, tile := range result.Tiles {
		if tile.ImageID == "demo:g" && (tile.Work != "星梦" || tile.Character != "白雪") {
			t.Fatalf("图块应回传作品与角色：%+v", tile)
		}
	}

	_, err = preview.Compose("demo", core.GridImageGenerateRequest{Tag: "nope"})
	if !core.IsGridImageRequestError(err) {
		t.Fatalf("未知目标应返回请求错误, got %v", err)
	}
	if _, err := preview.Compose("missing", core.GridImageGenerateRequest{Tag: "a"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("不存在的素材包应返回 ErrNotFound, got %v", err)
	}
}
