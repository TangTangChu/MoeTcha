package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTestPackDir 在临时目录里放一个最小可加载的 pack（meta.json + 占位图片文件，
// 加载只检查存在性，不需要真实图片内容）。
func writeTestPackDir(t *testing.T, metaJSON string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"p1.webp", "p2.webp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("stub"), 0o644); err != nil {
			t.Fatalf("写入图片占位文件失败: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(metaJSON), 0o644); err != nil {
		t.Fatalf("写入 meta.json 失败: %v", err)
	}
	return dir
}

const impliesPackMeta = `{
  "pack_name": "从属测试包",
  "tag_defs": {
    "双马尾": {"name": "双马尾", "implies": ["长发"]},
    "长发": {"name": "长发"}
  },
  "grid_images": [
    {"file": "p1.webp", "tags": ["双马尾"]},
    {"file": "p2.webp", "tags": ["长发"]}
  ]
}`

// TestLoadOnePackExpandsImplies 验证 implies 在包加载期展开为传递闭包，
// 且图内已有的标签不会重复追加。
func TestLoadOnePackExpandsImplies(t *testing.T) {
	dir := writeTestPackDir(t, impliesPackMeta)

	pack, err := loadOnePack("acg", dir, filepath.Join(dir, "meta.json"))
	if err != nil {
		t.Fatalf("loadOnePack failed: %v", err)
	}
	tags := pack.GridImages[0].Tags
	if !hasTag(tags, "长发") {
		t.Errorf("双马尾 应展开出从属标签 长发, got %v", tags)
	}
	if len(tags) != len([]string{"双马尾", "长发"}) {
		t.Errorf("标签不应重复, got %v", tags)
	}
}

// TestLoadOnePackImpliesChain 验证 implies 传递闭包：A→B、B→C 时 A 的图同时获得 C。
func TestLoadOnePackImpliesChain(t *testing.T) {
	meta := `{
  "pack_name": "链式从属",
  "tag_defs": {
    "双马尾": {"name": "双马尾", "implies": ["长发"]},
    "长发": {"name": "长发", "implies": ["头发"]},
    "头发": {"name": "头发"}
  },
  "grid_images": [
    {"file": "p1.webp", "tags": ["双马尾"]},
    {"file": "p2.webp", "tags": ["头发"]}
  ]
}`
	dir := writeTestPackDir(t, meta)
	pack, err := loadOnePack("acg", dir, filepath.Join(dir, "meta.json"))
	if err != nil {
		t.Fatalf("loadOnePack failed: %v", err)
	}
	tags := pack.GridImages[0].Tags
	for _, want := range []string{"长发", "头发"} {
		if !hasTag(tags, want) {
			t.Errorf("链式从属应展开出 %s, got %v", want, tags)
		}
	}
}

func TestLoadOnePackRejections(t *testing.T) {
	cases := []struct {
		name string
		meta string
		want string
	}{
		{
			name: "implies 自引用",
			meta: `{"pack_name":"x","tag_defs":{"双马尾":{"name":"双马尾","implies":["双马尾"]}},"grid_images":[{"file":"p1.webp","tags":["双马尾"]},{"file":"p2.webp","tags":["双马尾"]}]}`,
			want: "implies 包含自身",
		},
		{
			name: "标签跨维度归属",
			meta: `{"pack_name":"x","tag_groups":{"发色":["紫发","金发"],"瞳色":["紫发"]},"grid_images":[{"file":"p1.webp","tags":["紫发"]},{"file":"p2.webp","tags":["金发"]}]}`,
			want: "同时归属维度",
		},
		{
			name: "维度分组为空",
			meta: `{"pack_name":"x","tag_groups":{"发色":[]},"grid_images":[{"file":"p1.webp","tags":["紫发"]},{"file":"p2.webp","tags":["金发"]}]}`,
			want: "没有任何标签",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeTestPackDir(t, tc.meta)
			_, err := loadOnePack("acg", dir, filepath.Join(dir, "meta.json"))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("loadOnePack error = %v, want 包含 %q", err, tc.want)
			}
		})
	}
}
