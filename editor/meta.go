package editor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"moetcha/core"
)

const (
	defaultGridQuestion  = "请选出所有「{tag}」"
	defaultClickQuestion = "请点击图中{count}「{tag}」"
)

// Meta 是 meta.json 的结构化视图，字段类型复用 core，保证与服务端解析一致。
//
// extra 与未知顶层字段不进入此结构体，由原始 JSON 透传。
type Meta struct {
	PackName    string                 `json:"pack_name"`
	Author      string                 `json:"author,omitempty"`
	Version     string                 `json:"version,omitempty"`
	Description string                 `json:"description,omitempty"`
	TagDefs     map[string]core.TagDef `json:"tag_defs"`
	TagGroups   map[string][]string    `json:"tag_groups,omitempty"`
	Grid        *core.GridConfig       `json:"grid,omitempty"`
	Click       *core.ClickConfig      `json:"click,omitempty"`
	GridImages  []core.GridImageMeta   `json:"grid_images"`
	ClickImages []core.ClickImageMeta  `json:"click_images"`
}

// metaKeyOrder 是写入 meta.json 时的字段顺序，固定下来便于阅读 diff。
var metaKeyOrder = []string{
	"pack_name", "author", "version", "description",
	"tag_defs", "tag_groups", "grid", "click", "grid_images", "click_images",
}

var metaKeySet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(metaKeyOrder))
	for _, k := range metaKeyOrder {
		m[k] = struct{}{}
	}
	return m
}()

// DefaultMeta 返回一个新素材包的初始元数据：包名取目录名，配置用线上默认值。
func DefaultMeta(packID string) Meta {
	m := Meta{PackName: packID}
	m.Normalize()
	return m
}

// Normalize 把 null/缺失的集合补成空集合，并填充配置默认值。
func (m *Meta) Normalize() {
	m.PackName = strings.TrimSpace(m.PackName)

	if m.TagDefs == nil {
		m.TagDefs = make(map[string]core.TagDef)
	}
	for key, def := range m.TagDefs {
		if def.Similar == nil {
			def.Similar = []string{}
		}
		if def.Implies == nil {
			def.Implies = []string{}
		}
		m.TagDefs[key] = def
	}

	if m.TagGroups == nil {
		m.TagGroups = make(map[string][]string)
	}
	for group, tags := range m.TagGroups {
		if tags == nil {
			m.TagGroups[group] = []string{}
		}
	}

	if m.Grid == nil {
		m.Grid = &core.GridConfig{
			Size:       9,
			CorrectMin: 2,
			CorrectMax: 4,
			Question:   defaultGridQuestion,
		}
	}
	if m.Click == nil {
		m.Click = &core.ClickConfig{Question: defaultClickQuestion}
	}

	if m.GridImages == nil {
		m.GridImages = []core.GridImageMeta{}
	}
	for i := range m.GridImages {
		m.GridImages[i].Work = strings.TrimSpace(m.GridImages[i].Work)
		m.GridImages[i].Character = strings.TrimSpace(m.GridImages[i].Character)
		if m.GridImages[i].Tags == nil {
			m.GridImages[i].Tags = []string{}
		}
	}

	if m.ClickImages == nil {
		m.ClickImages = []core.ClickImageMeta{}
	}
	for i := range m.ClickImages {
		img := &m.ClickImages[i]
		img.Work = strings.TrimSpace(img.Work)
		if img.Regions == nil {
			img.Regions = []core.Region{}
		}
		for j := range img.Regions {
			img.Regions[j].Tag = strings.TrimSpace(img.Regions[j].Tag)
		}
	}
}

// parseMeta 解析磁盘上的 meta.json：结构化值给程序用，原始字段表用于透传未知键。
func parseMeta(raw []byte) (Meta, map[string]json.RawMessage, error) {
	var m Meta
	fields := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return m, fields, fmt.Errorf("meta.json 为空")
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, fields, fmt.Errorf("meta.json 解析失败：%w", err)
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return m, fields, fmt.Errorf("meta.json 解析失败：%w", err)
	}
	m.Normalize()
	return m, fields, nil
}

type kvPair struct {
	key string
	raw json.RawMessage
}

// marshalMeta 把元数据写成规范化的、字段顺序固定的 JSON。
//
// 已知字段按 metaKeyOrder 输出（空的可选字段省略），未知顶层字段与 extra
// 按键名排序后原样附加，因此"打开→保存"不会丢字段。
func marshalMeta(m Meta, passthrough map[string]json.RawMessage) ([]byte, error) {
	known := make([]kvPair, 0, len(metaKeyOrder))
	add := func(key string, v any) error {
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("序列化 %s 失败：%w", key, err)
		}
		known = append(known, kvPair{key: key, raw: raw})
		return nil
	}

	if err := add("pack_name", m.PackName); err != nil {
		return nil, err
	}
	for _, f := range []struct {
		key   string
		value string
	}{{"author", m.Author}, {"version", m.Version}, {"description", m.Description}} {
		if f.value != "" {
			if err := add(f.key, f.value); err != nil {
				return nil, err
			}
		}
	}
	if err := add("tag_defs", m.TagDefs); err != nil {
		return nil, err
	}
	if len(m.TagGroups) > 0 {
		if err := add("tag_groups", m.TagGroups); err != nil {
			return nil, err
		}
	}
	if m.Grid != nil {
		if err := add("grid", m.Grid); err != nil {
			return nil, err
		}
	}
	if m.Click != nil {
		if err := add("click", m.Click); err != nil {
			return nil, err
		}
	}
	if err := add("grid_images", m.GridImages); err != nil {
		return nil, err
	}
	if err := add("click_images", m.ClickImages); err != nil {
		return nil, err
	}

	unknown := make([]string, 0, len(passthrough))
	for key := range passthrough {
		if _, ok := metaKeySet[key]; ok || key == "" {
			continue
		}
		unknown = append(unknown, key)
	}
	sort.Strings(unknown)

	var buf bytes.Buffer
	buf.WriteString("{\n")
	total := len(known) + len(unknown)
	written := 0
	writeField := func(key string, raw json.RawMessage) error {
		var indented bytes.Buffer
		if err := json.Indent(&indented, raw, "  ", "  "); err != nil {
			return fmt.Errorf("格式化字段 %s 失败：%w", key, err)
		}
		buf.WriteString("  ")
		keyJSON, err := json.Marshal(key)
		if err != nil {
			return err
		}
		buf.Write(keyJSON)
		buf.WriteString(": ")
		buf.Write(indented.Bytes())
		written++
		if written < total {
			buf.WriteString(",")
		}
		buf.WriteString("\n")
		return nil
	}

	for _, pair := range known {
		if err := writeField(pair.key, pair.raw); err != nil {
			return nil, err
		}
	}
	for _, key := range unknown {
		if err := writeField(key, passthrough[key]); err != nil {
			return nil, err
		}
	}
	buf.WriteString("}\n")
	return buf.Bytes(), nil
}

// mergePassthrough 合并"磁盘上已有的未知字段"与"客户端提交的未知字段"：
// 客户端显式提交的同名键优先，其余保持磁盘原样。
func mergePassthrough(existing, incoming map[string]json.RawMessage) map[string]json.RawMessage {
	if len(existing) == 0 && len(incoming) == 0 {
		return nil
	}
	merged := make(map[string]json.RawMessage, len(existing)+len(incoming))
	for key, raw := range existing {
		if _, isKnown := metaKeySet[key]; isKnown {
			continue
		}
		merged[key] = raw
	}
	for key, raw := range incoming {
		if _, isKnown := metaKeySet[key]; isKnown {
			continue
		}
		merged[key] = raw
	}
	return merged
}
