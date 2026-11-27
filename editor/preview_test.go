package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"moetcha/core"
)

// buildPreviewPack 造一个能出两种题的最小素材包。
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

	grid := make([]core.GridImageMeta, 0, 6)
	for i := 0; i < 6; i++ {
		tag := "a"
		if i >= 3 {
			tag = "b"
		}
		file := importOne(string(rune('g'+i))+".png", 48, 48)
		grid = append(grid, core.GridImageMeta{File: file, Tags: []string{tag}})
	}
	clickFile := importOne("c.png", 64, 64)

	meta := DefaultMeta("demo")
	meta.TagDefs["a"] = tagDef("a")
	meta.TagDefs["b"] = tagDef("b")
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

	result, err := preview.Generate("demo", PreviewOptions{Kind: "grid"})
	if err != nil {
		t.Fatalf("Generate grid: %v", err)
	}
	if result.Type != "grid" || result.Grid == nil {
		t.Fatalf("result=%+v", result)
	}
	if len(result.Grid.Images) != 4 {
		t.Fatalf("应出 4 格，实际 %d", len(result.Grid.Images))
	}
	if len(result.Grid.CorrectNumbers) != 2 {
		t.Fatalf("答案数量应为 2，实际 %v", result.Grid.CorrectNumbers)
	}
	for _, image := range result.Grid.Images {
		if _, ok := preview.Asset(image.AssetKey); !ok {
			t.Fatalf("预览图资产缺失：%s", image.AssetKey)
		}
	}
}

func TestPreviewGridWithTagAndDifficulty(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	result, err := preview.Generate("demo", PreviewOptions{Kind: "grid", Tag: "b", Difficulty: "hard"})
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
	if _, err := preview.Generate("demo", PreviewOptions{Kind: "grid", Difficulty: "insane"}); err == nil {
		t.Fatalf("未知难度应报错")
	}
}

func TestPreviewClick(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	result, err := preview.Generate("demo", PreviewOptions{Kind: "click"})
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
	if _, err := preview.Generate("demo", PreviewOptions{Kind: "video"}); err == nil {
		t.Fatalf("未知类型应报错")
	}
}

func TestPreviewEmptyPackFails(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("empty"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	preview := newTestPreview(t, store)
	if _, err := preview.Generate("empty", PreviewOptions{Kind: "grid"}); err == nil {
		t.Fatalf("空素材包应无法生成题目")
	}
}

func TestPreviewRandomKindWithTag(t *testing.T) {
	store := buildPreviewPack(t)
	preview := newTestPreview(t, store)

	// 标签 a 同时存在于 Grid 与 Click：随机题型应能出两种题。
	seen := map[string]bool{}
	for i := 0; i < 30; i++ {
		result, err := preview.Generate("demo", PreviewOptions{Kind: "random", Tag: "a"})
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
