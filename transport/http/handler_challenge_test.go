package http

import (
	"strings"
	"testing"

	"moetcha/core"
)

func TestBuildChallengeSpecDefaults(t *testing.T) {
	spec, err := buildChallengeSpec(challengeRequest{})
	if err != nil {
		t.Fatalf("空请求不应报错: %v", err)
	}
	if spec.Kind != "" || spec.Tag != "" || spec.Work != "" || spec.Character != "" || spec.Dimension != "" || spec.Tags != nil {
		t.Errorf("空请求应产出零值约束, got %+v", spec)
	}
}

func TestBuildChallengeSpecTagsParsing(t *testing.T) {
	spec, err := buildChallengeSpec(challengeRequest{Tags: "紫发, 金发,,紫发"})
	if err != nil {
		t.Fatalf("tags 解析不应报错: %v", err)
	}
	if len(spec.Tags) != 2 || spec.Tags[0] != "紫发" || spec.Tags[1] != "金发" {
		t.Errorf("tags 应去空去重保序, got %v", spec.Tags)
	}
	if spec.Match != "" {
		t.Errorf("未指定 match 时应保持空值（引擎按 any 处理）, got %s", spec.Match)
	}
}

func TestBuildChallengeSpecValid(t *testing.T) {
	spec, err := buildChallengeSpec(challengeRequest{
		Type: "grid", Work: "星梦", Negate: true, Difficulty: "HARD",
	})
	if err != nil {
		t.Fatalf("合法 work+negate 请求不应报错: %v", err)
	}
	if spec.Kind != core.ChallengeGrid || spec.Work != "星梦" || !spec.Negate || spec.Difficulty != core.DiffHard {
		t.Errorf("spec 字段不符合预期, got %+v", spec)
	}
	spec, err = buildChallengeSpec(challengeRequest{Type: "grid", Character: "白毛"})
	if err != nil {
		t.Fatalf("合法 character 请求不应报错: %v", err)
	}
	if spec.Character != "白毛" {
		t.Errorf("character 应透传到约束, got %+v", spec)
	}
}

func TestBuildChallengeSpecRejections(t *testing.T) {
	cases := []struct {
		name string
		req  challengeRequest
		want string
	}{
		{"difficulty 非法", challengeRequest{Difficulty: "extreme"}, "difficulty"},
		{"match 非法", challengeRequest{Match: "both"}, "match"},
		{"tag 与 work 互斥", challengeRequest{Tag: "紫发", Work: "星梦"}, "四选一"},
		{"tag 与 tags 互斥", challengeRequest{Tag: "紫发", Tags: "金发"}, "四选一"},
		{"work 与 character 互斥", challengeRequest{Work: "星梦", Character: "白毛"}, "四选一"},
		{"match 需与 tags 搭配", challengeRequest{Match: "all"}, "搭配"},
		{"dimension 与 tag 互斥", challengeRequest{Dimension: "发色", Tag: "紫发"}, "dimension"},
		{"click 不支持 work", challengeRequest{Type: "click", Work: "星梦"}, "不支持 work"},
		{"click 不支持 character", challengeRequest{Type: "click", Character: "白毛"}, "不支持 work / character"},
		{"click 不支持 all 多标签", challengeRequest{Type: "click", Tags: "紫发,金发", Match: "all"}, "不支持 all"},
		{"negate 需要目标", challengeRequest{Negate: true}, "negate"},
		{"tags 全空", challengeRequest{Tags: " ,,"}, "不能为空"},
		{"tags 超上限", challengeRequest{Tags: "a,b,c,d,e"}, "最多"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := buildChallengeSpec(tc.req)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("buildChallengeSpec(%+v) error = %v, want 包含 %q", tc.req, err, tc.want)
			}
		})
	}
}
