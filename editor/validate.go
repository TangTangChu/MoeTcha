package editor

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Target 指出问题落在哪个对象上，前端据此跳转并高亮。
type Target struct {
	Kind  string `json:"kind,omitempty"` // grid | click | tag | pack
	File  string `json:"file,omitempty"`
	Tag   string `json:"tag,omitempty"`
	Index int    `json:"index,omitempty"`
}

// Issue 是一条校验问题。Code 稳定可供前端分类，Message 直接给人看。
type Issue struct {
	Scope   string  `json:"scope"`
	Code    string  `json:"code"`
	Message string  `json:"message"`
	Target  *Target `json:"target,omitempty"`
}

// 校验问题码。新增含义时同步前端 ValidationPanel 的展示分组。
const (
	IssuePackNameEmpty       = "PACK_NAME_EMPTY"
	IssueTagKeyEmpty         = "TAG_KEY_EMPTY"
	IssueTagNameEmpty        = "TAG_NAME_EMPTY"
	IssueTagSimilarSelf      = "TAG_SIMILAR_SELF"
	IssueTagSimilarEmpty     = "TAG_SIMILAR_EMPTY"
	IssueTagSimilarDuplicate = "TAG_SIMILAR_DUPLICATE"
	IssueTagSimilarMissing   = "TAG_SIMILAR_MISSING"
	IssueTagImpliesSelf      = "TAG_IMPLIES_SELF"
	IssueTagImpliesEmpty     = "TAG_IMPLIES_EMPTY"
	IssueTagImpliesDuplicate = "TAG_IMPLIES_DUPLICATE"
	IssueTagImpliesMissing   = "TAG_IMPLIES_MISSING"
	IssueTagGroupEmpty       = "TAG_GROUP_EMPTY"
	IssueTagGroupTagEmpty    = "TAG_GROUP_TAG_EMPTY"
	IssueTagGroupTagDup      = "TAG_GROUP_TAG_DUPLICATE"
	IssueTagGroupTagCross    = "TAG_GROUP_TAG_CROSS"
	IssueGridSizeTooSmall    = "GRID_SIZE_TOO_SMALL"
	IssueGridMinTooSmall     = "GRID_CORRECT_MIN_TOO_SMALL"
	IssueGridMaxBelowMin     = "GRID_CORRECT_MAX_BELOW_MIN"
	IssueGridMaxNotBelowSize = "GRID_CORRECT_MAX_NOT_BELOW_SIZE"
	IssueGridQuestionNoTag   = "GRID_QUESTION_MISSING_TAG"
	IssueClickQuestionNoTag  = "CLICK_QUESTION_MISSING_TAG"
	IssueClickCountNegative  = "CLICK_COUNT_NEGATIVE"
	IssueImageFileEmpty      = "IMAGE_FILE_EMPTY"
	IssueImageFileBadName    = "IMAGE_FILE_BAD_NAME"
	IssueImageFileMissing    = "IMAGE_FILE_MISSING"
	IssueImageDecodeFailed   = "IMAGE_DECODE_FAILED"
	IssueImageTagsEmpty      = "IMAGE_TAGS_EMPTY"
	IssueImageTagEmpty       = "IMAGE_TAG_EMPTY"
	IssueImageTagDuplicate   = "IMAGE_TAG_DUPLICATE"
	IssueImageStemDuplicate  = "IMAGE_STEM_DUPLICATE"
	IssueClickRegionsEmpty   = "CLICK_REGIONS_EMPTY"
	IssueRegionTagEmpty      = "REGION_TAG_EMPTY"
	IssueRegionRectInvalid   = "REGION_RECT_INVALID"
	IssueRegionOutOfBounds   = "REGION_OUT_OF_BOUNDS"
)

// dimFunc 返回图片的像素尺寸；解码失败返回 error。
// 传 nil 表示这次校验不打开图片（用于包列表的轻量检查）。
type dimFunc func(path string) (width, height int, err error)

// Validate 校验一份元数据，返回全部问题（不短路，便于前端一次性展示）。
// dir 为素材包目录；为空表示只做与文件无关的结构校验。
func Validate(m Meta, dir string, dims dimFunc) []Issue {
	issues := make([]Issue, 0, 8)
	add := func(scope, code, message string, target *Target) {
		issues = append(issues, Issue{Scope: scope, Code: code, Message: message, Target: target})
	}

	if strings.TrimSpace(m.PackName) == "" {
		add("pack_name", IssuePackNameEmpty, "包名不能为空", &Target{Kind: "pack"})
	}

	// ── 标签定义 ──
	tagKeys := make([]string, 0, len(m.TagDefs))
	for key := range m.TagDefs {
		tagKeys = append(tagKeys, key)
	}
	sort.Strings(tagKeys)
	for _, key := range tagKeys {
		def := m.TagDefs[key]
		scope := fmt.Sprintf("tag_defs[%s]", key)
		target := &Target{Kind: "tag", Tag: key}
		if strings.TrimSpace(key) == "" {
			add(scope, IssueTagKeyEmpty, "标签 key 不能为空", target)
		}
		if strings.TrimSpace(def.Name) == "" {
			add(scope, IssueTagNameEmpty, fmt.Sprintf("标签「%s」的显示名不能为空", key), target)
		}
		seen := make(map[string]struct{}, len(def.Similar))
		for _, similar := range def.Similar {
			if strings.TrimSpace(similar) == "" {
				add(scope, IssueTagSimilarEmpty, fmt.Sprintf("标签「%s」包含空的相似标签", key), target)
				continue
			}
			if similar == key {
				add(scope, IssueTagSimilarSelf, fmt.Sprintf("标签「%s」不能把自己列为相似标签", key), target)
				continue
			}
			if _, dup := seen[similar]; dup {
				add(scope, IssueTagSimilarDuplicate, fmt.Sprintf("标签「%s」包含重复的相似标签「%s」", key, similar), target)
				continue
			}
			seen[similar] = struct{}{}
			if _, ok := m.TagDefs[similar]; !ok {
				add(scope, IssueTagSimilarMissing, fmt.Sprintf("标签「%s」引用了不存在的相似标签「%s」", key, similar), target)
			}
		}
		seenImp := make(map[string]struct{}, len(def.Implies))
		for _, implied := range def.Implies {
			if strings.TrimSpace(implied) == "" {
				add(scope, IssueTagImpliesEmpty, fmt.Sprintf("标签「%s」包含空的从属标签", key), target)
				continue
			}
			if implied == key {
				add(scope, IssueTagImpliesSelf, fmt.Sprintf("标签「%s」不能从属于自己", key), target)
				continue
			}
			if _, dup := seenImp[implied]; dup {
				add(scope, IssueTagImpliesDuplicate, fmt.Sprintf("标签「%s」包含重复的从属标签「%s」", key, implied), target)
				continue
			}
			seenImp[implied] = struct{}{}
			if _, ok := m.TagDefs[implied]; !ok {
				add(scope, IssueTagImpliesMissing, fmt.Sprintf("标签「%s」从属于未定义的标签「%s」", key, implied), target)
			}
		}
	}

	// ── 维度分组 ──
	groupKeys := make([]string, 0, len(m.TagGroups))
	for group := range m.TagGroups {
		groupKeys = append(groupKeys, group)
	}
	sort.Strings(groupKeys)
	groupOwner := make(map[string]string, len(m.TagGroups))
	for _, group := range groupKeys {
		tags := m.TagGroups[group]
		scope := fmt.Sprintf("tag_groups[%s]", group)
		target := &Target{Kind: "pack"}
		if len(tags) == 0 {
			add(scope, IssueTagGroupEmpty, fmt.Sprintf("维度「%s」没有任何标签", group), target)
			continue
		}
		seen := make(map[string]struct{}, len(tags))
		for _, tag := range tags {
			if strings.TrimSpace(tag) == "" {
				add(scope, IssueTagGroupTagEmpty, fmt.Sprintf("维度「%s」包含空标签", group), target)
				continue
			}
			if _, dup := seen[tag]; dup {
				add(scope, IssueTagGroupTagDup, fmt.Sprintf("维度「%s」包含重复标签「%s」", group, tag), target)
				continue
			}
			seen[tag] = struct{}{}
			if prev, ok := groupOwner[tag]; ok && prev != group {
				add(scope, IssueTagGroupTagCross, fmt.Sprintf("标签「%s」同时归属维度「%s」与「%s」，一个标签只能属于一个维度", tag, prev, group), target)
				continue
			}
			groupOwner[tag] = group
		}
	}

	// ── 挑战配置 ──
	if g := m.Grid; g != nil {
		if g.Size < 4 {
			add("grid.size", IssueGridSizeTooSmall, fmt.Sprintf("Grid 图片数至少为 4，当前 %d", g.Size), &Target{Kind: "pack"})
		}
		if g.CorrectMin < 1 {
			add("grid.correct_min", IssueGridMinTooSmall, fmt.Sprintf("Grid 最少正确数至少为 1，当前 %d", g.CorrectMin), &Target{Kind: "pack"})
		}
		if g.CorrectMax < g.CorrectMin {
			add("grid.correct_max", IssueGridMaxBelowMin, fmt.Sprintf("Grid 最多正确数（%d）不能小于最少正确数（%d）", g.CorrectMax, g.CorrectMin), &Target{Kind: "pack"})
		}
		if g.Size > 0 && g.CorrectMax >= g.Size {
			add("grid.correct_max", IssueGridMaxNotBelowSize, fmt.Sprintf("Grid 最多正确数（%d）必须小于图片总数（%d）", g.CorrectMax, g.Size), &Target{Kind: "pack"})
		}
		if q := strings.TrimSpace(g.Question); q != "" && !strings.Contains(q, "{tag}") {
			add("grid.question", IssueGridQuestionNoTag, "Grid 问题模板必须包含 {tag}", &Target{Kind: "pack"})
		}
	}
	if c := m.Click; c != nil {
		if c.Count < 0 {
			add("click.count", IssueClickCountNegative, "Click 需点击数量不能为负数", &Target{Kind: "pack"})
		}
		if q := strings.TrimSpace(c.Question); q != "" && !strings.Contains(q, "{tag}") {
			add("click.question", IssueClickQuestionNoTag, "Click 问题模板必须包含 {tag}", &Target{Kind: "pack"})
		}
	}

	// ── 图片与区域 ──
	// grid 与 click 的 stem 共用同一命名空间（线上按文件名去扩展名推导 ID）。
	usedStems := make(map[string]string, len(m.GridImages)+len(m.ClickImages))

	checkFile := func(scope, kind, file string) (exists bool, width, height int) {
		if strings.TrimSpace(file) == "" {
			add(scope, IssueImageFileEmpty, "文件名不能为空", &Target{Kind: kind})
			return false, 0, 0
		}
		if err := checkBareName(file); err != nil {
			add(scope, IssueImageFileBadName, fmt.Sprintf("文件名不合法：%s", err.Error()), &Target{Kind: kind, File: file})
			return false, 0, 0
		}
		if !IsImageName(file) {
			add(scope, IssueImageFileBadName, fmt.Sprintf("不支持的图片扩展名：%s", file), &Target{Kind: kind, File: file})
			return false, 0, 0
		}
		stem := stemOf(file)
		if stem == "" {
			add(scope, IssueImageFileBadName, fmt.Sprintf("文件名无效：%s", file), &Target{Kind: kind, File: file})
			return false, 0, 0
		}
		if prev, dup := usedStems[strings.ToLower(stem)]; dup {
			add(scope, IssueImageStemDuplicate,
				fmt.Sprintf("图片文件名冲突：%s 与 %s 去扩展名后同名（%s）", file, prev, stem),
				&Target{Kind: kind, File: file})
			return false, 0, 0
		}
		usedStems[strings.ToLower(stem)] = file

		if dir == "" {
			return true, 0, 0
		}
		full := filepath.Join(dir, file)
		if !fileExists(full) {
			add(scope, IssueImageFileMissing, fmt.Sprintf("图片文件不存在：%s", file), &Target{Kind: kind, File: file})
			return false, 0, 0
		}
		if dims == nil {
			return true, 0, 0
		}
		w, h, err := dims(full)
		if err != nil {
			add(scope, IssueImageDecodeFailed, fmt.Sprintf("图片无法解码：%s", file), &Target{Kind: kind, File: file})
			return false, 0, 0
		}
		return true, w, h
	}

	for i, img := range m.GridImages {
		scope := fmt.Sprintf("grid_images[%d]", i)
		checkFile(scope, "grid", img.File)
		if len(img.Tags) == 0 {
			add(scope, IssueImageTagsEmpty, fmt.Sprintf("Grid 图片「%s」至少需要一个标签", img.File), &Target{Kind: "grid", File: img.File, Index: i})
		}
		seen := make(map[string]struct{}, len(img.Tags))
		blank := false
		for _, tag := range img.Tags {
			if strings.TrimSpace(tag) == "" {
				if !blank {
					add(scope, IssueImageTagEmpty, fmt.Sprintf("Grid 图片「%s」包含空标签", img.File), &Target{Kind: "grid", File: img.File, Index: i})
					blank = true
				}
				continue
			}
			if _, dup := seen[tag]; dup {
				add(scope, IssueImageTagDuplicate, fmt.Sprintf("Grid 图片「%s」包含重复标签「%s」", img.File, tag), &Target{Kind: "grid", File: img.File, Index: i, Tag: tag})
				continue
			}
			seen[tag] = struct{}{}
		}
	}

	for i, img := range m.ClickImages {
		scope := fmt.Sprintf("click_images[%d]", i)
		_, width, height := checkFile(scope, "click", img.File)
		if len(img.Regions) == 0 {
			add(scope, IssueClickRegionsEmpty, fmt.Sprintf("Click 图片「%s」至少需要一个区域", img.File), &Target{Kind: "click", File: img.File, Index: i})
		}
		for j, region := range img.Regions {
			rScope := fmt.Sprintf("%s.regions[%d]", scope, j)
			target := &Target{Kind: "click", File: img.File, Index: i}
			if strings.TrimSpace(region.Tag) == "" {
				add(rScope, IssueRegionTagEmpty, fmt.Sprintf("Click 图片「%s」的区域 #%d 标签不能为空", img.File, j+1), target)
			}
			if region.X < 0 || region.Y < 0 || region.Width <= 0 || region.Height <= 0 {
				add(rScope, IssueRegionRectInvalid,
					fmt.Sprintf("Click 图片「%s」的区域 #%d 矩形无效（x=%d y=%d w=%d h=%d）", img.File, j+1, region.X, region.Y, region.Width, region.Height),
					target)
				continue
			}
			if width > 0 && height > 0 && (region.X+region.Width > width || region.Y+region.Height > height) {
				add(rScope, IssueRegionOutOfBounds,
					fmt.Sprintf("Click 图片「%s」的区域 #%d 超出图片边界（图片 %d×%d）", img.File, j+1, width, height),
					target)
			}
		}
	}

	return issues
}

func stemOf(file string) string {
	base := file
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 {
		return ""
	}
	return strings.TrimSpace(base[:dot])
}
