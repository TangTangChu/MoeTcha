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

	tagDefs      map[string]TagDef              // tag → 定义（跨 pack 合并，冲突时报错）
	similarIndex map[string][]string            // tag → 生效相似标签：手工 similar ∪ 同维度组内其他标签 ∪ 同作品的其他角色
	tagGroups    map[string]map[string]struct{} // 维度组名 → 组内标签集合（跨 pack 合并）
	tagGroupOf   map[string]string              // 标签 → 所属维度组名
	works        map[string]struct{}            // 作品集合（grid 图 work 字段）
	characters   map[string]struct{}            // 角色集合（grid 图 character 字段）
	workChars    map[string][]string            // 作品 → 登场角色（按构建顺序），同作品角色互为相似标签
	packConfigs  map[string]packConfig
	packCount    int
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
		similarIndex:    make(map[string][]string),
		tagGroups:       make(map[string]map[string]struct{}),
		tagGroupOf:      make(map[string]string),
		works:           make(map[string]struct{}),
		characters:      make(map[string]struct{}),
		workChars:       make(map[string][]string),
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
				idx.tagDefs[tag] = TagDef{Name: existing.Name, Similar: merged, Implies: existing.Implies}
				continue
			}
			idx.tagDefs[tag] = def
		}

		// 合并维度分组：同组取并集；同标签跨组冲突直接报错（与单 pack 校验同一语义）。
		for group, tags := range pack.TagGroups {
			set, ok := idx.tagGroups[group]
			if !ok {
				set = make(map[string]struct{}, len(tags))
				idx.tagGroups[group] = set
			}
			for _, tag := range tags {
				if prev, ok := idx.tagGroupOf[tag]; ok && prev != group {
					return fmt.Errorf("pack=%s 标签 %s 同时归属维度 %s 与 %s", packID, tag, prev, group)
				}
				idx.tagGroupOf[tag] = group
				set[tag] = struct{}{}
			}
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
			// 作品名与角色名作为伪标签并入 Grid 标签索引，使它们可以像标签一样出题；
			// 与内容标签同名时只保留标签一侧，避免同一图重复入列。
			if img.Work != "" {
				idx.works[img.Work] = struct{}{}
				if !hasTag(img.Tags, img.Work) {
					idx.gridTagIndex[img.Work] = append(idx.gridTagIndex[img.Work], gid)
				}
			}
			if img.Character != "" {
				idx.characters[img.Character] = struct{}{}
				if img.Work != "" && !hasTag(idx.workChars[img.Work], img.Character) {
					idx.workChars[img.Work] = append(idx.workChars[img.Work], img.Character)
				}
				if !hasTag(img.Tags, img.Character) && img.Character != img.Work {
					idx.gridTagIndex[img.Character] = append(idx.gridTagIndex[img.Character], gid)
				}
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

	// 相似标签生效值 = 手工 similar ∪ 同维度组内其他标签（末次构建统一推导）。
	idx.buildSimilarIndex()
	return nil
}

// buildSimilarIndex 为全部已知标签（tag_defs 与维度分组）推导生效相似集合。
// 维度组内的其他成员就是天然的"同维度近似值"干扰源（ACG 属性词如 发色/瞳色），
// 手工 similar 保留为跨维度的补充覆盖，两者取并集。
// 同一作品下的角色同样互为相似标签：同画风的其余角色是角色题最有价值的近似干扰源。
func (idx *Indexer) buildSimilarIndex() {
	addPeer := func(tag, peer string) {
		if peer == tag {
			return
		}
		list := idx.similarIndex[tag]
		if hasTag(list, peer) {
			return
		}
		idx.similarIndex[tag] = append(list, peer)
	}
	for tag, def := range idx.tagDefs {
		for _, s := range def.Similar {
			addPeer(tag, s)
		}
	}
	for _, tags := range idx.tagGroups {
		for tag := range tags {
			for peer := range tags {
				addPeer(tag, peer)
			}
		}
	}
	for _, names := range idx.workChars {
		for _, name := range names {
			for _, peer := range names {
				addPeer(name, peer)
			}
		}
	}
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

// SimilarTags 返回标签的生效相似集合：手工 similar ∪ 同维度组内其他标签。
func (idx *Indexer) SimilarTags(tag string) []string {
	return idx.similarIndex[tag]
}

// HasDimension 判断维度分组是否存在（跨 pack 合并后）。
func (idx *Indexer) HasDimension(group string) bool {
	_, ok := idx.tagGroups[group]
	return ok
}

// DimensionTags 返回维度分组内的全部标签（排序稳定）。
func (idx *Indexer) DimensionTags(group string) []string {
	set := idx.tagGroups[group]
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for tag := range set {
		out = append(out, tag)
	}
	sort.Strings(out)
	return out
}

// IsWork 判断名字是否为索引内出现过的作品名。
func (idx *Indexer) IsWork(name string) bool {
	_, ok := idx.works[name]
	return ok
}

// IsCharacter 判断名字是否为索引内出现过的角色名。
func (idx *Indexer) IsCharacter(name string) bool {
	_, ok := idx.characters[name]
	return ok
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
