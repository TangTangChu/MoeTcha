package core

import (
	"fmt"
	"sort"
	"strings"
)

// packConfig 存储单个 pack 的挑战配置。
type packConfig struct {
	Grid  GridConfig
	Click ClickConfig
}

type Indexer struct {
	gridImages      map[string]GridImageMeta
	gridTagIndex    map[string][]string
	gridBareIDIndex map[string][]GridImageMeta

	clickImages   map[string]ClickImageMeta
	clickTagIndex map[string][]string

	tagDefs     map[string]TagDef // tag → 定义（跨 pack 合并，冲突时报错）
	packConfigs map[string]packConfig
	packCount   int
}

func NewIndexer(provider PackProvider) (*Indexer, error) {
	packs, err := provider.LoadPacks()
	if err != nil {
		return nil, err
	}
	return BuildIndexer(packs)
}

// BuildIndexer 从已加载的 packs 构建索引，不重新读盘（区别于 NewIndexer）。
// serve 启动与控制台 reload 都先 LoadPacks 再 BuildIndexer，避免同一批
// 素材被扫描两遍（DirectoryProvider 每次调用都会重新读盘）。
func BuildIndexer(packs []Pack) (*Indexer, error) {
	idx := &Indexer{
		gridImages:      make(map[string]GridImageMeta),
		gridTagIndex:    make(map[string][]string),
		gridBareIDIndex: make(map[string][]GridImageMeta),
		clickImages:     make(map[string]ClickImageMeta),
		clickTagIndex:   make(map[string][]string),
		tagDefs:         make(map[string]TagDef),
		packConfigs:     make(map[string]packConfig),
	}

	if err := idx.BuildFromPacks(packs); err != nil {
		return nil, err
	}

	return idx, nil
}

func (idx *Indexer) BuildFromPacks(packs []Pack) error {
	idx.packCount = len(packs)
	for _, pack := range packs {
		packID := pack.ID
		if packID == "" {
			return fmt.Errorf("pack 缺少 ID")
		}

		// 存储 pack 级配置
		idx.packConfigs[packID] = packConfig{
			Grid:  pack.ResolvedGridConfig(),
			Click: pack.ResolvedClickConfig(),
		}

		// 合并 tag 定义
		for tag, def := range pack.TagDefs {
			if existing, ok := idx.tagDefs[tag]; ok {
				if existing.Name != def.Name {
					return fmt.Errorf("tag=%s 在不同 pack 中 display_name 冲突: %q vs %q", tag, existing.Name, def.Name)
				}
				// similar 合并（取并集）
				merged := mergeSimilar(existing.Similar, def.Similar)
				idx.tagDefs[tag] = TagDef{Name: existing.Name, Similar: merged}
				continue
			}
			idx.tagDefs[tag] = def
		}

		for _, img := range pack.GridImages {
			gid := globalImageID(packID, img.ID)
			if _, exists := idx.gridImages[gid]; exists {
				return fmt.Errorf("Grid 图片全局ID冲突: %s", gid)
			}

			idx.gridImages[gid] = img
			for _, tag := range img.Tags {
				idx.gridTagIndex[tag] = append(idx.gridTagIndex[tag], gid)
			}
			// 作品名作为伪标签并入 Grid 标签索引，使作品可像标签一样出题；
			// 与内容标签同名时只保留标签一侧，避免同一图重复入列。
			if img.Work != "" && !hasTag(img.Tags, img.Work) {
				idx.gridTagIndex[img.Work] = append(idx.gridTagIndex[img.Work], gid)
			}
			idx.gridBareIDIndex[img.ID] = append(idx.gridBareIDIndex[img.ID], img)
		}

		for _, img := range pack.ClickImages {
			gid := globalImageID(packID, img.ID)
			if _, exists := idx.clickImages[gid]; exists {
				return fmt.Errorf("Click 图片全局ID冲突: %s", gid)
			}

			idx.clickImages[gid] = img
			for _, region := range img.Regions {
				idx.clickTagIndex[region.Tag] = append(idx.clickTagIndex[region.Tag], gid)
			}
		}
	}

	return nil
}

func mergeSimilar(a, b []string) []string {
	set := make(map[string]struct{}, len(a)+len(b))
	for _, s := range a {
		set[s] = struct{}{}
	}
	for _, s := range b {
		set[s] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	return out
}

func globalImageID(packID, imageID string) string {
	return packID + ":" + imageID
}

// IndexerCounts 索引规模快照，供启动信息与控制台 status / reload 展示。
type IndexerCounts struct {
	Packs       int
	GridImages  int
	GridTags    int
	ClickImages int
	ClickTags   int
}

func (idx *Indexer) Counts() IndexerCounts {
	return IndexerCounts{
		Packs:       idx.packCount,
		GridImages:  len(idx.gridImages),
		GridTags:    len(idx.gridTagIndex),
		ClickImages: len(idx.clickImages),
		ClickTags:   len(idx.clickTagIndex),
	}
}

// --- tag 查询 ---

func (idx *Indexer) TagDisplay(tag string) string {
	if def, ok := idx.tagDefs[tag]; ok {
		return def.Name
	}
	return tag
}

func (idx *Indexer) SimilarTags(tag string) []string {
	if def, ok := idx.tagDefs[tag]; ok {
		return def.Similar
	}
	return nil
}

// --- pack 配置查询：按 tag 所在 pack 中贡献图片最多的 pack 的配置 ---

func (idx *Indexer) GridConfigForTag(tag string) GridConfig {
	packID := idx.bestPackForTag(tag, idx.gridTagIndex)
	if cfg, ok := idx.packConfigs[packID]; ok {
		return cfg.Grid
	}
	return defaultGridConfig()
}

func (idx *Indexer) ClickConfigForTag(tag string) ClickConfig {
	packID := idx.bestPackForTag(tag, idx.clickTagIndex)
	if cfg, ok := idx.packConfigs[packID]; ok {
		return cfg.Click
	}
	return defaultClickConfig()
}

func (idx *Indexer) bestPackForTag(tag string, tagIndex map[string][]string) string {
	gids := tagIndex[tag]
	counts := make(map[string]int, len(gids))
	for _, gid := range gids {
		packID := extractPackID(gid)
		counts[packID]++
	}
	best, bestN := "", 0
	for pid, n := range counts {
		if n > bestN {
			best, bestN = pid, n
		}
	}
	return best
}

func extractPackID(globalID string) string {
	if i := strings.LastIndex(globalID, ":"); i >= 0 {
		return globalID[:i]
	}
	return globalID
}

// --- 原有的图像查询 ---

func (idx *Indexer) GetAllGridTags() []string {
	tags := make([]string, 0, len(idx.gridTagIndex))
	for tag := range idx.gridTagIndex {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	return tags
}

func (idx *Indexer) GetAllClickTags() []string {
	tags := make([]string, 0, len(idx.clickTagIndex))
	for tag := range idx.clickTagIndex {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	return tags
}

func (idx *Indexer) GetGridImagesByTag(tag string) []GridImageMeta {
	ids := idx.gridTagIndex[tag]
	imgs := make([]GridImageMeta, 0, len(ids))
	for _, id := range ids {
		img, ok := idx.gridImages[id]
		if ok {
			imgs = append(imgs, img)
		}
	}
	return imgs
}

func (idx *Indexer) GetClickImagesByTag(tag string) []ClickImageMeta {
	ids := idx.clickTagIndex[tag]
	imgs := make([]ClickImageMeta, 0, len(ids))
	for _, id := range ids {
		img, ok := idx.clickImages[id]
		if ok {
			imgs = append(imgs, img)
		}
	}
	return imgs
}

func (idx *Indexer) GetGridImage(globalID string) (GridImageMeta, bool) {
	img, ok := idx.gridImages[globalID]
	return img, ok
}

// GetGridImagesByBareID 返回裸 ID（不含 pack 前缀）匹配的全部图片，可能多于一张。
func (idx *Indexer) GetGridImagesByBareID(bareID string) []GridImageMeta {
	return idx.gridBareIDIndex[bareID]
}

func (idx *Indexer) GetClickImage(globalID string) (ClickImageMeta, bool) {
	img, ok := idx.clickImages[globalID]
	return img, ok
}

func (idx *Indexer) AllGridImages() []GridImageMeta {
	out := make([]GridImageMeta, 0, len(idx.gridImages))
	for _, img := range idx.gridImages {
		out = append(out, img)
	}
	sort.Slice(out, func(i, j int) bool {
		return globalImageID(out[i].PackID, out[i].ID) < globalImageID(out[j].PackID, out[j].ID)
	})
	return out
}

func (idx *Indexer) AllClickImages() []ClickImageMeta {
	out := make([]ClickImageMeta, 0, len(idx.clickImages))
	for _, img := range idx.clickImages {
		out = append(out, img)
	}
	sort.Slice(out, func(i, j int) bool {
		return globalImageID(out[i].PackID, out[i].ID) < globalImageID(out[j].PackID, out[j].ID)
	})
	return out
}
