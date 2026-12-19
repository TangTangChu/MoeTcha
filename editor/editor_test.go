package editor

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"moetcha/core"
)

// newTestStore 在临时目录里建一个仓储，缩略图缓存放在另一个临时目录。
func newTestStore(t *testing.T) *Store {
	t.Helper()
	root := t.TempDir()
	thumbs := t.TempDir()
	store, err := NewStore(Options{Root: root, ThumbDir: thumbs})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return store
}

// writePNG 生成一张渐变 PNG，尺寸可控。
func writePNG(t *testing.T, path string, width, height int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 128, A: 255})
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func tagDef(name string) core.TagDef {
	return core.TagDef{Name: name, Similar: []string{}}
}

func TestValidatePackID(t *testing.T) {
	valid := []string{"P1", "demo", "素材包", "animals-01", "a_b.c", "包 1"}
	for _, id := range valid {
		if err := ValidatePackID(id); err != nil {
			t.Errorf("ValidatePackID(%q) 不应失败：%v", id, err)
		}
	}

	invalid := []string{
		"", "  ", "..", ".", ".hidden", "a/b", `a\b`, `a:b`, "CON", "com1", "a.", "a ",
		"a\x01b", strings.Repeat("x", 65),
	}
	for _, id := range invalid {
		if err := ValidatePackID(id); err == nil {
			t.Errorf("ValidatePackID(%q) 应该失败", id)
		}
	}
}

func TestValidateFileName(t *testing.T) {
	valid := []string{"a.webp", "图 1.png", "x-Y_2.jpg", "b.JPEG"}
	for _, name := range valid {
		if err := ValidateFileName(name); err != nil {
			t.Errorf("ValidateFileName(%q) 不应失败：%v", name, err)
		}
	}

	invalid := []string{"a.txt", "../a.webp", "a/b.webp", `a\b.webp`, "CON.webp", "a.webp ", ".webp", ""}
	for _, name := range invalid {
		if err := ValidateFileName(name); err == nil {
			t.Errorf("ValidateFileName(%q) 应该失败", name)
		}
	}
}

func TestSanitizeStem(t *testing.T) {
	cases := map[string]string{
		`C:\fakepath\图 1.PNG`: "图_1",
		"/tmp/abc.webp":       "abc",
		"":                    "image",
		"con":                 "_con",
		"  ..  ":              "image",
		"a<b>c.png":           "a_b_c",
	}
	for input, want := range cases {
		if got := SanitizeStem(input); got != want {
			t.Errorf("SanitizeStem(%q)=%q, want %q", input, got, want)
		}
	}
}

func TestMetaRoundTripPreservesUnknownFields(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}

	meta := DefaultMeta("demo")
	meta.PackName = "演示包"
	meta.TagDefs["人物"] = tagDef("人物")
	raw, err := marshalMeta(meta, nil)
	if err != nil {
		t.Fatalf("marshalMeta: %v", err)
	}
	// 手工塞入未知顶层字段与 extra，模拟别的工具写入的扩展字段。
	body := strings.TrimSuffix(strings.TrimSpace(string(raw)), "}")
	body += `,
  "extra": {"source": "winui"},
  "x_custom": "keep-me"
}
`
	if _, err := store.SaveMeta("demo", []byte(body)); err != nil {
		t.Fatalf("SaveMeta: %v", err)
	}

	saved := readFileString(t, filepath.Join(store.Root(), "demo", "meta.json"))
	if !strings.Contains(saved, `"source": "winui"`) || !strings.Contains(saved, `"x_custom": "keep-me"`) {
		t.Fatalf("未知字段没有被保留：\n%s", saved)
	}
	if strings.Index(saved, `"pack_name"`) > strings.Index(saved, `"tag_defs"`) {
		t.Fatalf("字段顺序不符合规范：\n%s", saved)
	}
}

func TestMetaNormalizesNulls(t *testing.T) {
	meta, _, err := parseMeta([]byte(`{"pack_name":"x","tag_defs":null,"grid":null,"click":null,"grid_images":null}`))
	if err != nil {
		t.Fatalf("parseMeta: %v", err)
	}
	if meta.TagDefs == nil || meta.Grid == nil || meta.Click == nil {
		t.Fatalf("默认值没有补齐：%+v", meta)
	}
	if meta.Grid.Size != 9 || meta.Grid.CorrectMin != 2 || meta.Grid.CorrectMax != 4 {
		t.Errorf("Grid 默认值不对：%+v", *meta.Grid)
	}
	if meta.GridImages == nil || meta.ClickImages == nil {
		t.Errorf("集合应被补成空数组")
	}
}

func TestValidateRules(t *testing.T) {
	base := func() Meta {
		meta := DefaultMeta("demo")
		meta.PackName = "演示"
		return meta
	}

	cases := []struct {
		name   string
		mutate func(*Meta)
		code   string
	}{
		{"empty pack name", func(m *Meta) { m.PackName = "" }, IssuePackNameEmpty},
		{"tag name empty", func(m *Meta) { m.TagDefs["a"] = core.TagDef{Name: ""} }, IssueTagNameEmpty},
		{"similar self", func(m *Meta) {
			m.TagDefs["a"] = core.TagDef{Name: "a", Similar: []string{"a"}}
		}, IssueTagSimilarSelf},
		{"similar missing", func(m *Meta) {
			m.TagDefs["a"] = core.TagDef{Name: "a", Similar: []string{"nope"}}
		}, IssueTagSimilarMissing},
		{"grid size", func(m *Meta) { m.Grid.Size = 3 }, IssueGridSizeTooSmall},
		{"grid max not below size", func(m *Meta) { m.Grid.CorrectMax = 9 }, IssueGridMaxNotBelowSize},
		{"grid question", func(m *Meta) { m.Grid.Question = "请选择" }, IssueGridQuestionNoTag},
		{"click question", func(m *Meta) { m.Click.Question = "请点击" }, IssueClickQuestionNoTag},
		{"click negative", func(m *Meta) { m.Click.Count = -1 }, IssueClickCountNegative},
		{"grid tags empty", func(m *Meta) {
			m.GridImages = []core.GridImageMeta{{File: "a.webp", Tags: []string{}}}
		}, IssueImageTagsEmpty},
		{"grid tag duplicate", func(m *Meta) {
			m.GridImages = []core.GridImageMeta{{File: "a.webp", Tags: []string{"a", "a"}}}
		}, IssueImageTagDuplicate},
		{"region rect invalid", func(m *Meta) {
			m.ClickImages = []core.ClickImageMeta{{File: "c.webp", Regions: []core.Region{{Tag: "a", X: -1, Y: 0, Width: 10, Height: 10}}}}
		}, IssueRegionRectInvalid},
		{"region tag empty", func(m *Meta) {
			m.ClickImages = []core.ClickImageMeta{{File: "c.webp", Regions: []core.Region{{X: 0, Y: 0, Width: 10, Height: 10}}}}
		}, IssueRegionTagEmpty},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := base()
			tc.mutate(&meta)
			issues := Validate(meta, "", nil)
			found := false
			for _, issue := range issues {
				if issue.Code == tc.code {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("期望出现 %s，实际：%+v", tc.code, issues)
			}
		})
	}
}

func TestStoreCreateLoadListDelete(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := store.Create("demo"); err == nil {
		t.Fatalf("重复创建应失败")
	}

	packs, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(packs) != 1 || packs[0].ID != "demo" {
		t.Fatalf("List=%+v", packs)
	}

	data, err := store.Load("demo")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if data.Meta.PackName != "demo" || len(data.Issues) != 0 {
		t.Fatalf("Load=%+v", data)
	}

	if err := store.DeletePack("demo"); err != nil {
		t.Fatalf("DeletePack: %v", err)
	}
	if _, err := store.Load("demo"); err == nil {
		t.Fatalf("删除后 Load 应失败")
	}
}

func TestStoreRejectsInvalidPaths(t *testing.T) {
	store := newTestStore(t)
	for _, id := range []string{"../evil", "a/b", "..", ""} {
		if _, err := store.Create(id); err == nil {
			t.Errorf("Create(%q) 应该失败", id)
		}
	}
}

func TestSaveMetaRejectsInvalidPack(t *testing.T) {
	store := newTestStore(t)
	if _, err := store.Create("demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	meta := DefaultMeta("demo")
	meta.GridImages = []core.GridImageMeta{{File: "missing.webp", Tags: []string{"a"}}}
	raw, err := marshalMeta(meta, nil)
	if err != nil {
		t.Fatalf("marshalMeta: %v", err)
	}
	_, err = store.SaveMeta("demo", raw)
	if err == nil {
		t.Fatalf("缺失图片时保存应失败")
	}
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("错误类型应为 *ValidationError，实际 %T: %v", err, err)
	}
	if len(verr.Issues) == 0 {
		t.Fatalf("应携带问题明细")
	}
}

// TestMetaWorkFieldBackwardCompat 验证作品字段：旧包没有 work 时保存不落盘，
// 新包的 work 会被清洗（去首尾空白），空值不写入 meta.json。
func TestMetaWorkFieldBackwardCompat(t *testing.T) {
	meta, _, err := parseMeta([]byte(`{"pack_name":"x","grid_images":[{"file":"a.webp","tags":["猫"]}],"click_images":[{"file":"b.webp","regions":[{"tag":"猫","x":0,"y":0,"width":1,"height":1}]}]}`))
	if err != nil {
		t.Fatalf("parseMeta: %v", err)
	}
	if meta.GridImages[0].Work != "" || meta.ClickImages[0].Work != "" {
		t.Fatalf("旧包的 work 应为空：%+v %+v", meta.GridImages[0], meta.ClickImages[0])
	}
	raw, err := marshalMeta(meta, nil)
	if err != nil {
		t.Fatalf("marshalMeta: %v", err)
	}
	if bytes.Contains(raw, []byte(`"work"`)) {
		t.Fatalf("空 work 不应写入 meta.json：%s", raw)
	}

	meta.GridImages[0].Work = "原神"
	meta.ClickImages[0].Work = "崩坏：星穹铁道"
	if issues := Validate(meta, "", nil); len(issues) != 0 {
		t.Fatalf("带 work 的合法 meta 不应有校验问题：%+v", issues)
	}
	raw, err = marshalMeta(meta, nil)
	if err != nil {
		t.Fatalf("marshalMeta: %v", err)
	}
	if !bytes.Contains(raw, []byte(`"work": "原神"`)) || !bytes.Contains(raw, []byte(`"work": "崩坏：星穹铁道"`)) {
		t.Fatalf("work 未正确落盘：%s", raw)
	}

	// 带空白 work 的 meta 走解析路径时应被清洗，空 work 落盘时省略。
	padded, _, err := parseMeta([]byte(`{"pack_name":"x","grid_images":[{"file":"a.webp","tags":["猫"],"work":"  原神  "}]}`))
	if err != nil {
		t.Fatalf("parseMeta: %v", err)
	}
	if padded.GridImages[0].Work != "原神" {
		t.Fatalf("work 应被清洗：%q", padded.GridImages[0].Work)
	}
}

// TestMetaCharacterField 验证角色字段：没有角色的图片保存时不落盘，
// 有角色时原样落盘并通过校验，纯空白的角色名在规整后视为未填。
func TestMetaCharacterField(t *testing.T) {
	meta, _, err := parseMeta([]byte(`{"pack_name":"x","grid_images":[{"file":"a.webp","tags":["猫"],"character":" "}]}`))
	if err != nil {
		t.Fatalf("parseMeta: %v", err)
	}
	if meta.GridImages[0].Character != "" {
		t.Fatalf("纯空白的角色名应规整为未填，got %q", meta.GridImages[0].Character)
	}
	raw, err := marshalMeta(meta, nil)
	if err != nil {
		t.Fatalf("marshalMeta: %v", err)
	}
	if bytes.Contains(raw, []byte(`"character"`)) {
		t.Fatalf("没有角色的图片不应写入 character：%s", raw)
	}

	meta.GridImages[0].Character = "白雪"
	if issues := Validate(meta, "", nil); len(issues) != 0 {
		t.Fatalf("带 character 的合法 meta 不应有校验问题：%+v", issues)
	}
	raw, err = marshalMeta(meta, nil)
	if err != nil {
		t.Fatalf("marshalMeta: %v", err)
	}
	if !bytes.Contains(raw, []byte(`"character": "白雪"`)) {
		t.Fatalf("character 未正确落盘：%s", raw)
	}
}
