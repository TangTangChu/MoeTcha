package editor

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	genwebp "github.com/gen2brain/webp"

	"moetcha/core"
)

func TestImportImageConvertsToWebPWithUniqueNames(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	source := filepath.Join(t.TempDir(), "图 1.png")
	writePNG(t, source, 64, 48)
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("read png: %v", err)
	}

	first, err := store.ImportImage("demo", "图 1.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportImage: %v", err)
	}
	if first.Name != "图_1.webp" || first.Width != 64 || first.Height != 48 {
		t.Fatalf("first=%+v", first)
	}
	second, err := store.ImportImage("demo", "图 1.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportImage 2: %v", err)
	}
	if second.Name != "图_1_1.webp" {
		t.Fatalf("重名应加后缀，实际 %s", second.Name)
	}

	written, err := os.ReadFile(filepath.Join(store.Root(), "demo", first.Name))
	if err != nil {
		t.Fatalf("read webp: %v", err)
	}
	img, err := genwebp.Decode(bytes.NewReader(written))
	if err != nil {
		t.Fatalf("decode webp: %v", err)
	}
	if img.Bounds().Dx() != 64 || img.Bounds().Dy() != 48 {
		t.Fatalf("尺寸被改变：%v", img.Bounds())
	}
}

func TestImportRejectsOversizedPixels(t *testing.T) {
	store, err := NewStore(Options{Root: t.TempDir(), ThumbDir: t.TempDir(), MaxPixels: 100})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	source := filepath.Join(t.TempDir(), "big.png")
	writePNG(t, source, 40, 40)
	data, _ := os.ReadFile(source)
	if _, err := store.ImportImage("demo", "big.png", bytes.NewReader(data)); !errors.Is(err, ErrTooManyPixels) {
		t.Fatalf("期望 ErrTooManyPixels，实际 %v", err)
	}
}

func TestImportRejectsNonImage(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := store.ImportImage("demo", "a.webp", strings.NewReader("not an image")); err == nil {
		t.Fatalf("非图片内容应被拒绝")
	}
}

func TestCropKeepsOriginalAndResetRestores(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	source := filepath.Join(t.TempDir(), "a.png")
	writePNG(t, source, 64, 48)
	data, _ := os.ReadFile(source)
	imported, err := store.ImportImage("demo", "a.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportImage: %v", err)
	}

	cropped, err := store.Crop("demo", imported.Name, 8, 4, 32, 0)
	if err != nil {
		t.Fatalf("Crop: %v", err)
	}
	if cropped.Width != 32 || cropped.Height != 32 {
		t.Fatalf("crop=%+v", cropped)
	}

	dir := filepath.Join(store.Root(), "demo")
	original, err := store.OriginalPath(dir, imported.Name)
	if err != nil {
		t.Fatalf("OriginalPath: %v", err)
	}
	if !fileExists(original) {
		t.Fatalf("原图缓存应已建立：%s", original)
	}
	if width, height, err := store.dimensions(original); err != nil || width != 64 || height != 48 {
		t.Fatalf("原图尺寸应保持整幅：%dx%d err=%v", width, height, err)
	}

	if _, err := store.Crop("demo", imported.Name, 60, 0, 32, 0); !errors.Is(err, ErrInvalidCrop) {
		t.Fatalf("越界裁剪应返回 ErrInvalidCrop，实际 %v", err)
	}

	state, err := store.CropState("demo", imported.Name)
	if err != nil {
		t.Fatalf("CropState: %v", err)
	}
	if state == nil || state.X != 8 || state.Y != 4 || state.Size != 32 {
		t.Fatalf("裁剪记录不对：%+v", state)
	}

	restored, err := store.ResetCrop("demo", imported.Name)
	if err != nil {
		t.Fatalf("ResetCrop: %v", err)
	}
	if restored.Width != 64 || restored.Height != 48 {
		t.Fatalf("还原后尺寸不对：%+v", restored)
	}
}

func TestThumbnailScalesAndCaches(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	source := filepath.Join(t.TempDir(), "a.png")
	writePNG(t, source, 64, 48)
	data, _ := os.ReadFile(source)
	imported, err := store.ImportImage("demo", "a.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportImage: %v", err)
	}

	thumb, resized, err := store.Thumbnail("demo", imported.Name, 32)
	if err != nil {
		t.Fatalf("Thumbnail: %v", err)
	}
	if !resized {
		t.Fatalf("64px 宽的图缩到 32px 应触发缩放")
	}
	img, err := genwebp.Decode(bytes.NewReader(thumb))
	if err != nil {
		t.Fatalf("decode thumb: %v", err)
	}
	if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 24 {
		t.Fatalf("缩略图尺寸=%v", img.Bounds())
	}

	again, _, err := store.Thumbnail("demo", imported.Name, 32)
	if err != nil {
		t.Fatalf("Thumbnail 2: %v", err)
	}
	if !bytes.Equal(thumb, again) {
		t.Fatalf("第二次应命中缓存并返回同样字节")
	}
}

func TestDeleteFileRespectsReferences(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	source := filepath.Join(t.TempDir(), "a.png")
	writePNG(t, source, 32, 32)
	data, _ := os.ReadFile(source)
	imported, err := store.ImportImage("demo", "a.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportImage: %v", err)
	}

	meta := DefaultMeta("demo")
	meta.GridImages = []core.GridImageMeta{{File: imported.Name, Tags: []string{"a"}}}
	meta.TagDefs["a"] = tagDef("a")
	raw, err := marshalMeta(meta, nil)
	if err != nil {
		t.Fatalf("marshalMeta: %v", err)
	}
	if _, err := store.SaveMeta("demo", raw); err != nil {
		t.Fatalf("SaveMeta: %v", err)
	}

	if err := store.DeleteFile("demo", imported.Name); !errors.Is(err, ErrFileInUse) {
		t.Fatalf("被引用时应拒绝删除，实际 %v", err)
	}

	meta.GridImages = nil
	raw, _ = marshalMeta(meta, nil)
	if _, err := store.SaveMeta("demo", raw); err != nil {
		t.Fatalf("SaveMeta 2: %v", err)
	}
	if err := store.DeleteFile("demo", imported.Name); err != nil {
		t.Fatalf("未被引用时应可删除：%v", err)
	}
	if _, err := os.Stat(filepath.Join(store.Root(), "demo", imported.Name)); !os.IsNotExist(err) {
		t.Fatalf("文件应已删除")
	}
}

func TestInspectReportsLoadable(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	source := filepath.Join(t.TempDir(), "a.png")
	writePNG(t, source, 32, 32)
	data, _ := os.ReadFile(source)
	imported, err := store.ImportImage("demo", "a.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportImage: %v", err)
	}
	meta := DefaultMeta("demo")
	meta.TagDefs["人物"] = tagDef("人物")
	meta.GridImages = []core.GridImageMeta{{File: imported.Name, Tags: []string{"人物"}}}
	raw, _ := marshalMeta(meta, nil)
	if _, err := store.SaveMeta("demo", raw); err != nil {
		t.Fatalf("SaveMeta: %v", err)
	}

	result, err := store.Inspect("demo")
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !result.Loadable {
		t.Fatalf("应可被加载：%+v", result)
	}
	if result.Counts == nil || result.Counts.GridImages != 1 {
		t.Fatalf("计数不对：%+v", result.Counts)
	}
}

func TestInspectReportsBrokenMeta(t *testing.T) {
	store := newTestStore(t)
	dir := filepath.Join(store.Root(), "broken")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	result, err := store.Inspect("broken")
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if result.Loadable || result.Error == "" {
		t.Fatalf("坏 meta 应不可加载：%+v", result)
	}
}
