package core

import (
	"errors"
	"strings"
	"testing"
)

// TestCharacterPseudoTagIndexing 验证角色名作为伪标签并入 Grid 索引，
// 与内容标签同名时同一张图只入列一次。
func TestCharacterPseudoTagIndexing(t *testing.T) {
	idx := buildCharacterTestIndexer(t)

	if got := idx.GetGridImagesByTag("白雪"); len(got) != 2 {
		t.Errorf("按角色 白雪 取图应得 2 张，实际 %d", len(got))
	}
	if !idx.IsCharacter("白雪") || idx.IsCharacter("白发") || idx.IsCharacter("星梦") {
		t.Errorf("IsCharacter 判断错误: 白雪=%v 白发=%v 星梦=%v", idx.IsCharacter("白雪"), idx.IsCharacter("白发"), idx.IsCharacter("星梦"))
	}
	if !hasTag(idx.GetAllGridTags(), "阿月") {
		t.Errorf("角色名应出现在 Grid 标签列表中")
	}

	dup, err := BuildIndexer([]Pack{{
		ID: "dup", PackName: "重名测试包",
		GridImages: []GridImageMeta{
			{ID: "a", File: "a.webp", PackID: "dup", Path: "/tmp/a.webp", Tags: []string{"白雪"}, Character: "白雪"},
			{ID: "b", File: "b.webp", PackID: "dup", Path: "/tmp/b.webp", Tags: []string{"黑发"}, Character: "白雪"},
		},
	}})
	if err != nil {
		t.Fatalf("BuildIndexer: %v", err)
	}
	if got := dup.GetGridImagesByTag("白雪"); len(got) != 2 {
		t.Errorf("标签与角色同名的图应去重入列，共 2 张，实际 %d", len(got))
	}
}

// TestSimilarAutoDerivedFromSharedWork 验证同作品的角色互为相似标签，
// 不同作品的角色与没有作品的角色不被推导出相似关系。
func TestSimilarAutoDerivedFromSharedWork(t *testing.T) {
	idx := buildCharacterTestIndexer(t)

	similar := idx.SimilarTags("白雪")
	if !hasTag(similar, "小雪") {
		t.Errorf("SimilarTags(白雪) 应含同作品的 小雪, got %v", similar)
	}
	if hasTag(similar, "阿月") {
		t.Errorf("SimilarTags(白雪) 不应含其他作品的 阿月, got %v", similar)
	}
	if hasTag(idx.SimilarTags("阿月"), "白雪") {
		t.Errorf("阿月 是 月影 下唯一角色，不应推导出相似角色")
	}
}

// TestGenerateGridChallengeByCharacter 验证按角色出 Grid 题：
// 正确图全部是该角色的图片，干扰图不含该角色；随机题型只落到 Grid 侧。
func TestGenerateGridChallengeByCharacter(t *testing.T) {
	engine := NewEngine(buildCharacterTestIndexer(t))

	chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{
		Kind: ChallengeRandom, Difficulty: DiffMedium, Character: "白雪",
	})
	if err != nil {
		t.Fatalf("GenerateChallengeWithSpec: %v", err)
	}
	if chal.Type != ChallengeGrid || chal.Tag != "白雪" || !strings.Contains(chal.Question, "白雪") {
		t.Fatalf("result=%+v", chal)
	}
	if len(chal.Grid.CorrectImageIDs) == 0 {
		t.Fatal("正确图不应为空")
	}
	for _, item := range chal.Grid.Images {
		hasCharacter := strings.Contains(item.Path, "snow_01") || strings.Contains(item.Path, "snow_03")
		correct := hasTag(chal.Grid.CorrectImageIDs, item.ImageID)
		if correct != hasCharacter {
			t.Errorf("图片 %s 是否为正确图 = %v，与是否包含角色 白雪 = %v 不一致", item.Path, correct, hasCharacter)
		}
	}

	chal, err = engine.GenerateChallengeWithSpec(ChallengeSpec{
		Kind: ChallengeGrid, Difficulty: DiffMedium, Character: "白雪", Negate: true,
	})
	if err != nil {
		t.Fatalf("角色否定题: %v", err)
	}
	if !strings.Contains(chal.Question, "不是") {
		t.Errorf("角色否定题面应包含「不是」, got %q", chal.Question)
	}
	for _, id := range chal.Grid.CorrectImageIDs {
		if path := findGridPath(chal, id); strings.Contains(path, "snow_01") || strings.Contains(path, "snow_03") {
			t.Errorf("否定题正确图 %s 不应包含角色 白雪", path)
		}
	}
}

// TestSimilarWorkAffectsDistractors 验证手工配置的相似作品参与干扰项挑选：
// hard 难度下干扰图优先取相似作品的图片。
func TestSimilarWorkAffectsDistractors(t *testing.T) {
	idx, err := BuildIndexer([]Pack{{
		ID: "works", PackName: "相似作品测试包",
		TagDefs: map[string]TagDef{"乙": {Name: "乙", Similar: []string{"丙"}}},
		Grid:    &GridConfig{Size: 3, CorrectMin: 1, CorrectMax: 1},
		GridImages: []GridImageMeta{
			{ID: "a1", File: "a1.webp", PackID: "works", Path: "/tmp/a1.webp", Tags: []string{"短发"}, Work: "甲"},
			{ID: "b1", File: "b1.webp", PackID: "works", Path: "/tmp/b1.webp", Tags: []string{"短发"}, Work: "乙"},
			{ID: "c1", File: "c1.webp", PackID: "works", Path: "/tmp/c1.webp", Tags: []string{"长发"}, Work: "丙"},
			{ID: "c2", File: "c2.webp", PackID: "works", Path: "/tmp/c2.webp", Tags: []string{"长发"}, Work: "丙"},
		},
	}})
	if err != nil {
		t.Fatalf("BuildIndexer: %v", err)
	}
	engine := NewEngine(idx)
	for i := 0; i < 20; i++ {
		chal, err := engine.GenerateChallengeWithSpec(ChallengeSpec{
			Kind: ChallengeGrid, Difficulty: DiffHard, Work: "乙",
		})
		if err != nil {
			t.Fatalf("GenerateChallengeWithSpec: %v", err)
		}
		for _, item := range chal.Grid.Images {
			if strings.Contains(item.Path, "a1") {
				t.Fatalf("hard 难度下相似作品 丙 有 2 张图可用，干扰项不应取到不相似的 甲：%s", item.Path)
			}
		}
	}
}

func TestCharacterSpecRejected(t *testing.T) {
	engine := NewEngine(buildCharacterTestIndexer(t))
	cases := []ChallengeSpec{
		{Kind: ChallengeGrid, Character: "不存在的角色"},
		{Kind: ChallengeRandom, Character: "不存在的角色"},
		{Kind: ChallengeClick, Character: "白雪"},
	}
	for _, spec := range cases {
		if _, err := engine.GenerateChallengeWithSpec(spec); !errors.Is(err, ErrInvalidChallengeParam) {
			t.Errorf("spec %+v 应返回 ErrInvalidChallengeParam, got %v", spec, err)
		}
	}
}
