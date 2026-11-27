package core

import (
	"errors"
	"strings"
	"testing"
)

// buildACGIndexer 构造带维度分组与作品标注的测试索引，模拟 ACG 属性词标签体系。
// 图片标签已按 implies 语义手工展开（双马尾→长发），展开逻辑本身由
// provider_dir 的加载测试单独覆盖。
func buildACGIndexer(t *testing.T) *Indexer {
	t.Helper()
	provider := &mockPackProvider{
		packs: []Pack{
			{
				ID:       "acg",
				PackName: "ACG 测试包",
				TagDefs: map[string]TagDef{
					"紫发":  {Name: "紫色头发"},
					"金发":  {Name: "金色头发"},
					"碧瞳":  {Name: "碧色眼睛"},
					"红瞳":  {Name: "红色眼睛"},
					"双马尾": {Name: "双马尾", Implies: []string{"长发"}},
					"长发":  {Name: "长发"},
				},
				TagGroups: map[string][]string{
					"发色": {"紫发", "金发"},
					"瞳色": {"碧瞳", "红瞳"},
				},
				Grid: &GridConfig{Size: 9, CorrectMin: 2, CorrectMax: 4},
				GridImages: []GridImageMeta{
					{ID: "p1", File: "p1.webp", Tags: []string{"紫发", "碧瞳", "双马尾", "长发"}, PackID: "acg", Path: "/tmp/p1.webp"},
					{ID: "p2", File: "p2.webp", Tags: []string{"紫发", "红瞳"}, PackID: "acg", Path: "/tmp/p2.webp"},
					{ID: "p3", File: "p3.webp", Tags: []string{"金发", "碧瞳"}, Work: "星梦", PackID: "acg", Path: "/tmp/p3.webp"},
					{ID: "p4", File: "p4.webp", Tags: []string{"金发", "红瞳"}, Work: "星梦", PackID: "acg", Path: "/tmp/p4.webp"},
					{ID: "p5", File: "p5.webp", Tags: []string{"紫发"}, PackID: "acg", Path: "/tmp/p5.webp"},
				},
				ClickImages: []ClickImageMeta{
					{
						ID: "c1", File: "c1.webp", PackID: "acg", Path: "/tmp/c1.webp",
						Regions: []Region{
							{Tag: "紫发", X: 0, Y: 0, Width: 10, Height: 10},
							{Tag: "紫发", X: 20, Y: 0, Width: 10, Height: 10},
							{Tag: "金发", X: 40, Y: 0, Width: 10, Height: 10},
						},
					},
					{
						ID: "c2", File: "c2.webp", PackID: "acg", Path: "/tmp/c2.webp",
						Regions: []Region{
							{Tag: "金发", X: 0, Y: 0, Width: 10, Height: 10},
						},
					},
				},
			},
		},
	}
	idx, err := NewIndexer(provider)
	if err != nil {
		t.Fatalf("NewIndexer failed: %v", err)
	}
	return idx
}

// TestSimilarAutoDerivedFromGroups 验证相似标签的维度自动推导：
// 同组其他成员成为生效相似标签，手工 similar 仍然生效，跨维度不混入。
func TestSimilarAutoDerivedFromGroups(t *testing.T) {
	idx := buildACGIndexer(t)

	similar := idx.SimilarTags("紫发")
	if !hasTag(similar, "金发") {
		t.Errorf("SimilarTags(紫发) 应含同维度组员 金发, got %v", similar)
	}
	if hasTag(similar, "碧瞳") {
		t.Errorf("SimilarTags(紫发) 不应含跨维度标签 碧瞳, got %v", similar)
	}
	if !hasTag(idx.SimilarTags("碧瞳"), "红瞳") {
		t.Errorf("SimilarTags(碧瞳) 应含同维度组员 红瞳")
	}
	// 无分组、无手工 similar 的标签保持为空。
	if s := idx.SimilarTags("长发"); len(s) != 0 {
		t.Errorf("SimilarTags(长发) 应为空, got %v", s)
	}
}

// TestDimensionTagPool 验证维度出题池的过滤与校验。
func TestDimensionTagPool(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))

	pool, err := engine.gridTagPool("发色")
	if err != nil {
		t.Fatalf("gridTagPool(发色) failed: %v", err)
	}
	if len(pool) != 2 || !hasTag(pool, "紫发") || !hasTag(pool, "金发") {
		t.Errorf("gridTagPool(发色) = %v, want [紫发 金发]", pool)
	}
	// 作品伪标签不属于任何维度，维度池内不应出现。
	if hasTag(pool, "星梦") {
		t.Errorf("gridTagPool(发色) 不应含作品名 星梦, got %v", pool)
	}

	if _, err := engine.gridTagPool("不存在"); !errors.Is(err, ErrInvalidChallengeParam) {
		t.Errorf("未知维度应返回 ErrInvalidChallengeParam, got %v", err)
	}

	clickPool, err := engine.clickTagPool("发色")
	if err != nil {
		t.Fatalf("clickTagPool(发色) failed: %v", err)
	}
	if len(clickPool) != 2 {
		t.Errorf("clickTagPool(发色) = %v, want [紫发 金发]", clickPool)
	}
}

// TestGridCompositeAll 验证多标签 all 匹配：正确图必须同时命中全部目标。
func TestGridCompositeAll(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{
		Kind:       ChallengeGrid,
		Difficulty: DiffEasy,
		Tags:       []string{"紫发", "碧瞳"},
		Match:      MatchAll,
	})
	if err != nil {
		t.Fatalf("GenerateChallengeWithSpec failed: %v", err)
	}
	if !strings.Contains(chal.Question, "且") {
		t.Errorf("all 匹配题面应包含「且」, got %q", chal.Question)
	}
	if len(chal.Grid.CorrectImageIDs) != 1 {
		t.Fatalf("同时命中 紫发+碧瞳 的图只有 p1, correct = %d", len(chal.Grid.CorrectImageIDs))
	}
	correctPath := findGridPath(chal, chal.Grid.CorrectImageIDs[0])
	if !strings.Contains(correctPath, "p1") {
		t.Errorf("正确图应为 p1, got %s", correctPath)
	}
}

// TestGridCompositeAny 验证多标签 any 匹配：命中任一目标的图都是正确答案。
func TestGridCompositeAny(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{
		Kind:       ChallengeGrid,
		Difficulty: DiffHard,
		Tags:       []string{"紫发", "碧瞳"},
		Match:      MatchAny,
	})
	if err != nil {
		t.Fatalf("GenerateChallengeWithSpec failed: %v", err)
	}
	if !strings.Contains(chal.Question, "或") {
		t.Errorf("any 匹配题面应包含「或」, got %q", chal.Question)
	}
	// 命中集 p1/p2/p3/p5 共 4 张，hard 难度下干扰项来自补集（p4）。
	if len(chal.Grid.CorrectImageIDs) != 4 {
		t.Fatalf("any 匹配 correct = %d, want 4", len(chal.Grid.CorrectImageIDs))
	}
	if len(chal.Grid.Images) != 5 {
		t.Fatalf("any 匹配网格总数 = %d, want 5", len(chal.Grid.Images))
	}
}

// TestGridNegate 验证否定题：正确图为补集，干扰项全部来自目标命中集。
func TestGridNegate(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{
		Kind:       ChallengeGrid,
		Difficulty: DiffMedium,
		Tag:        "紫发",
		Negate:     true,
	})
	if err != nil {
		t.Fatalf("GenerateChallengeWithSpec failed: %v", err)
	}
	if !strings.Contains(chal.Question, "不是") {
		t.Errorf("否定题面应包含「不是」, got %q", chal.Question)
	}
	correctSet := make(map[string]struct{}, len(chal.Grid.CorrectImageIDs))
	for _, id := range chal.Grid.CorrectImageIDs {
		correctSet[id] = struct{}{}
		path := findGridPath(chal, id)
		if gridHasTagByPath(engine, path, "紫发") {
			t.Errorf("否定题正确图 %s 不应命中目标 紫发", path)
		}
	}
	for _, item := range chal.Grid.Images {
		_, isCorrect := correctSet[item.ImageID]
		isTarget := gridHasTagByPath(engine, item.Path, "紫发")
		if !isCorrect && !isTarget {
			t.Errorf("否定题干扰图 %s 应命中目标 紫发", item.Path)
		}
	}
}

// TestGridNegateWork 验证作品域的否定出题。
func TestGridNegateWork(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{
		Kind:       ChallengeGrid,
		Difficulty: DiffMedium,
		Work:       "星梦",
		Negate:     true,
	})
	if err != nil {
		t.Fatalf("GenerateChallengeWithSpec failed: %v", err)
	}
	for _, id := range chal.Grid.CorrectImageIDs {
		path := findGridPath(chal, id)
		if strings.Contains(path, "p3") || strings.Contains(path, "p4") {
			t.Errorf("否定题正确图 %s 不应属于作品 星梦", path)
		}
	}
}

// TestRandomKindWithWorkSkipsClick 验证 work 约束下随机题型只会落到 Grid 侧。
func TestRandomKindWithWorkSkipsClick(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	for i := 0; i < 10; i++ {
		chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{Kind: ChallengeRandom, Work: "星梦"})
		if err != nil {
			t.Fatalf("GenerateChallengeWithSpec failed: %v", err)
		}
		if chal.Type != ChallengeGrid {
			t.Fatalf("work 出题不应落到 Click 侧, got %s", chal.Type)
		}
	}
}

// TestRandomKindWithDimension 验证维度约束下随机出题的标签池被正确收缩。
func TestRandomKindWithDimension(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{Kind: ChallengeRandom, Dimension: "发色"})
	if err != nil {
		t.Fatalf("GenerateChallengeWithSpec failed: %v", err)
	}
	if chal.Tag != "紫发" && chal.Tag != "金发" {
		t.Errorf("维度 发色 下随机出题的 tag = %s, want 紫发/金发", chal.Tag)
	}
}

// TestClickNegate 验证 Click 否定题：点击全部不命中目标标签的区域。
func TestClickNegate(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{
		Kind:       ChallengeClick,
		Difficulty: DiffMedium,
		Tag:        "紫发",
		Negate:     true,
	})
	if err != nil {
		t.Fatalf("GenerateChallengeWithSpec failed: %v", err)
	}
	if !strings.Contains(chal.Question, "不是") {
		t.Errorf("否定题面应包含「不是」, got %q", chal.Question)
	}
	if chal.Click.Required != 1 || len(chal.Click.Regions) != 1 {
		t.Fatalf("c1 中非 紫发 区域只有 1 个, required=%d regions=%d", chal.Click.Required, len(chal.Click.Regions))
	}
	if chal.Click.Regions[0].Tag == "紫发" {
		t.Errorf("否定题目标区域不应命中 紫发")
	}
}

// TestClickCompositeAny 验证 Click 多目标 any 匹配：命中任一目标标签的区域都需点击。
func TestClickCompositeAny(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	// 候选图随机（c1 或 c2），等到多区域的 c1 来验证全量入选。
	var chal *ChallengeInternal
	var err error
	for i := 0; i < 100; i++ {
		chal, err = engine.GenerateChallengeWithSpec(ChallengeSpec{
			Kind:       ChallengeClick,
			Difficulty: DiffMedium,
			Tags:       []string{"紫发", "金发"},
		})
		if err != nil {
			t.Fatalf("GenerateChallengeWithSpec failed: %v", err)
		}
		if strings.Contains(chal.Click.Image.Path, "c1") {
			break
		}
	}
	if !strings.Contains(chal.Click.Image.Path, "c1") {
		t.Fatalf("100 次内未抽到 c1，候选池异常")
	}
	if chal.Click.Required != 3 || len(chal.Click.Regions) != 3 {
		t.Fatalf("c1 中命中 紫发/金发 的区域应全部入选, required=%d regions=%d", chal.Click.Required, len(chal.Click.Regions))
	}
	for _, region := range chal.Click.Regions {
		if region.Tag != "紫发" && region.Tag != "金发" {
			t.Errorf("目标区域 tag = %s, 应属于目标集合", region.Tag)
		}
	}
}

// TestClickSpecRejected 验证 Click 侧不支持的约束组合。
func TestClickSpecRejected(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	cases := []ChallengeSpec{
		{Kind: ChallengeClick, Work: "星梦"},
		{Kind: ChallengeClick, Tags: []string{"紫发", "金发"}, Match: MatchAll},
	}
	for _, spec := range cases {
		if _, err := engine.GenerateChallengeWithSpec(spec); !errors.Is(err, ErrInvalidChallengeParam) {
			t.Errorf("spec %+v 应返回 ErrInvalidChallengeParam, got %v", spec, err)
		}
	}
}

// TestGridSpecRejected 验证 Grid 侧的参数校验。
func TestGridSpecRejected(t *testing.T) {
	engine := NewEngine(buildACGIndexer(t))
	cases := []ChallengeSpec{
		{Kind: ChallengeGrid, Tag: "不存在的标签"},
		{Kind: ChallengeGrid, Work: "不存在的作品"},
		{Kind: ChallengeGrid, Dimension: "不存在的维度"},
		{Kind: ChallengeGrid, Dimension: "发色", Tag: "紫发"},
		{Kind: ChallengeGrid, Tags: []string{"a", "b", "c", "d", "e"}},
		{Kind: ChallengeGrid, Tags: []string{"不存在"}},
		{Kind: ChallengeGrid, Match: "wrong"},
	}
	for _, spec := range cases {
		if _, err := engine.GenerateChallengeWithSpec(spec); !errors.Is(err, ErrInvalidChallengeParam) {
			t.Errorf("spec %+v 应返回 ErrInvalidChallengeParam, got %v", spec, err)
		}
	}
}

func findGridPath(chal *ChallengeInternal, imageID string) string {
	for _, item := range chal.Grid.Images {
		if item.ImageID == imageID {
			return item.Path
		}
	}
	return ""
}

// gridHasTagByPath 按挑战内泄露的源图路径反查图片标签（测试索引路径即 /tmp/<id>.webp）。
func gridHasTagByPath(engine *Engine, path string, tag string) bool {
	id := strings.TrimSuffix(strings.TrimPrefix(path, "/tmp/"), ".webp")
	for _, img := range engine.Indexer().AllGridImages() {
		if img.ID == id {
			return hasTag(img.Tags, tag) || img.Work == tag
		}
	}
	return false
}
