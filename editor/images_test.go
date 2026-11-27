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

	cropped, err := store.Crop("demo", imported.Name, imported.Name, 8, 4, 32, 0)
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

	if _, err := store.Crop("demo", imported.Name, imported.Name, 60, 0, 32, 0); !errors.Is(err, ErrInvalidCrop) {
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

func TestCropDerivesNewFilesFromOneSource(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	source := filepath.Join(t.TempDir(), "sheet.png")
	writePNG(t, source, 64, 48)
	data, _ := os.ReadFile(source)
	imported, err := store.ImportImage("demo", "sheet.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportImage: %v", err)
	}

	first, err := store.Crop("demo", imported.Name, "cat.webp", 0, 0, 16, 0)
	if err != nil {
		t.Fatalf("derive cat: %v", err)
	}
	if first.Name != "cat.webp" || first.Width != 16 || first.Height != 16 {
		t.Fatalf("first=%+v", first)
	}
	second, err := store.Crop("demo", imported.Name, "dog.webp", 16, 8, 24, 0)
	if err != nil {
		t.Fatalf("derive dog: %v", err)
	}
	if second.Width != 24 || second.Height != 24 {
		t.Fatalf("second=%+v", second)
	}

	dir := filepath.Join(store.Root(), "demo")
	if width, height, err := store.dimensions(filepath.Join(dir, imported.Name)); err != nil || width != 64 || height != 48 {
		t.Fatalf("源图应保持整幅：%dx%d err=%v", width, height, err)
	}
	original, err := store.OriginalPath(dir, imported.Name)
	if err != nil {
		t.Fatalf("OriginalPath: %v", err)
	}
	if width, height, err := store.dimensions(original); err != nil || width != 64 || height != 48 {
		t.Fatalf("源图取景原图应保持整幅：%dx%d err=%v", width, height, err)
	}
	for _, name := range []string{imported.Name, "cat.webp", "dog.webp"} {
		state, err := store.CropState("demo", name)
		if err != nil || state != nil {
			t.Fatalf("%s 不应产生裁剪记录：state=%+v err=%v", name, state, err)
		}
	}

	// 派生图以自身内容为起点继续原位取景。
	recropped, err := store.Crop("demo", "cat.webp", "cat.webp", 0, 0, 8, 0)
	if err != nil {
		t.Fatalf("recrop: %v", err)
	}
	if recropped.Width != 8 || recropped.Height != 8 {
		t.Fatalf("recrop=%+v", recropped)
	}
	state, err := store.CropState("demo", "cat.webp")
	if err != nil || state == nil || state.Size != 8 {
		t.Fatalf("原位取景应留下裁剪记录：state=%+v err=%v", state, err)
	}
}

func TestCropOverwriteResetsTargetLineage(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	source := filepath.Join(t.TempDir(), "a.png")
	writePNG(t, source, 64, 64)
	data, _ := os.ReadFile(source)
	imported, err := store.ImportImage("demo", "a.png", bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportImage: %v", err)
	}

	// 目标文件先有自己的一套取景线：原位裁剪 + 原图缓存 + 裁剪记录。
	if _, err := store.Crop("demo", imported.Name, imported.Name, 0, 0, 32, 0); err != nil {
		t.Fatalf("in-place crop: %v", err)
	}
	dir := filepath.Join(store.Root(), "demo")
	original, err := store.OriginalPath(dir, imported.Name)
	if err != nil {
		t.Fatalf("OriginalPath: %v", err)
	}
	if !fileExists(original) {
		t.Fatalf("原图缓存应存在：%s", original)
	}

	// 用其它源派生覆盖它：旧取景线随之清空。
	if _, err := store.Crop("demo", "nonexist.webp", imported.Name, 0, 0, 16, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("期望 ErrNotFound，实际 %v", err)
	}

	big := filepath.Join(t.TempDir(), "big.png")
	writePNG(t, big, 64, 64)
	bigData, _ := os.ReadFile(big)
	bigImported, err := store.ImportImage("demo", "big.png", bytes.NewReader(bigData))
	if err != nil {
		t.Fatalf("ImportImage big: %v", err)
	}
	if _, err := store.Crop("demo", bigImported.Name, imported.Name, 8, 8, 16, 0); err != nil {
		t.Fatalf("derive overwrite: %v", err)
	}
	if state, err := store.CropState("demo", imported.Name); err != nil || state != nil {
		t.Fatalf("被覆盖后旧裁剪记录应作废：state=%+v err=%v", state, err)
	}
	if fileExists(original) {
		t.Fatalf("被覆盖后旧原图缓存应作废：%s", original)
	}
	if width, height, err := store.dimensions(filepath.Join(dir, imported.Name)); err != nil || width != 16 || height != 16 {
		t.Fatalf("覆盖后内容应为派生结果：%dx%d err=%v", width, height, err)
	}
}

func TestCropSurvivesLostOriginals(t *testing.T) {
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

	if _, err := store.Crop("demo", imported.Name, imported.Name, 8, 4, 32, 0); err != nil {
		t.Fatalf("in-place crop: %v", err)
	}
	if _, err := store.Crop("demo", imported.Name, "tile.webp", 16, 16, 16, 0); err != nil {
		t.Fatalf("derive tile: %v", err)
	}

	// 原图缓存整体丢失：已保存的图片与派生图都不受影响。
	if err := os.RemoveAll(filepath.Join(store.Root(), "demo", ".moetcha-editor")); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	dir := filepath.Join(store.Root(), "demo")
	if width, height, err := store.dimensions(filepath.Join(dir, "tile.webp")); err != nil || width != 16 || height != 16 {
		t.Fatalf("派生图应保持完好：%dx%d err=%v", width, height, err)
	}

	// 重新打开取景时按当前图片重建原图，旧裁剪记录随原图一起作废。
	if _, err := store.EnsureOriginal("demo", imported.Name); err != nil {
		t.Fatalf("EnsureOriginal: %v", err)
	}
	state, err := store.CropState("demo", imported.Name)
	if err != nil || state != nil {
		t.Fatalf("原图重建后旧裁剪记录应作废：state=%+v err=%v", state, err)
	}

	// 以重建后的原图为参照继续裁剪与派生。
	if _, err := store.Crop("demo", imported.Name, imported.Name, 0, 0, 16, 0); err != nil {
		t.Fatalf("recrop after loss: %v", err)
	}
	if _, err := store.Crop("demo", "tile.webp", "tile.webp", 0, 0, 8, 0); err != nil {
		t.Fatalf("recrop tile after loss: %v", err)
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
