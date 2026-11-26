package editor

import (
	"fmt"
	"os"
	"path/filepath"

	"moetcha/core"
)

// IndexerCounts 是索引器的计数快照（与线上控制台 status 同源）。
type IndexerCounts struct {
	Packs       int `json:"packs"`
	GridImages  int `json:"grid_images"`
	GridTags    int `json:"grid_tags"`
	ClickImages int `json:"click_images"`
	ClickTags   int `json:"click_tags"`
}

// InspectResult 是素材包检查的结果：
// 先做编辑器校验，再用与线上相同的加载器与索引构建。
type InspectResult struct {
	Loadable bool           `json:"loadable"`
	Error    string         `json:"error,omitempty"`
	Counts   *IndexerCounts `json:"counts,omitempty"`
	Issues   []Issue        `json:"issues"`
}

// Inspect 在编辑器进程内验证"这个包能不能被线上服务加载"。
func (s *Store) Inspect(packID string) (InspectResult, error) {
	dir, err := s.existingPackDir(packID)
	if err != nil {
		return InspectResult{}, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, metaFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return InspectResult{Issues: []Issue{{
				Scope: "meta.json", Code: "META_MISSING", Message: "素材包缺少 meta.json",
			}}}, nil
		}
		return InspectResult{}, fmt.Errorf("读取 meta.json 失败：%w", err)
	}
	meta, _, err := parseMeta(raw)
	if err != nil {
		return InspectResult{Error: err.Error(), Issues: []Issue{{
			Scope: "meta.json", Code: "META_INVALID", Message: err.Error(),
		}}}, nil
	}

	result := InspectResult{Issues: Validate(meta, dir, s.dimensions)}
	if len(result.Issues) > 0 {
		result.Error = result.Issues[0].Message
		return result, nil
	}

	pack, err := core.LoadPackFromDir(packID, dir)
	if err != nil {
		result.Error = err.Error()
		return result, nil
	}
	idx, err := core.BuildIndexer([]core.Pack{*pack})
	if err != nil {
		result.Error = err.Error()
		return result, nil
	}
	counts := idx.Counts()
	result.Loadable = true
	result.Counts = &IndexerCounts{
		Packs:       counts.Packs,
		GridImages:  counts.GridImages,
		GridTags:    counts.GridTags,
		ClickImages: counts.ClickImages,
		ClickTags:   counts.ClickTags,
	}
	return result, nil
}
