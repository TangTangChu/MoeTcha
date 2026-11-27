package editor

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"moetcha/core"
)

// PreviewConfig 是预览用服务实例的参数，直接取自线上配置。
type PreviewConfig struct {
	Render          core.RenderConfig
	TTL             time.Duration
	Difficulty      core.Difficulty
	MaxAttempts     int
	MaxSourcePixels int
	GridWebPMethod  int
}

// PreviewGridImage 是预览网格中的一格。File 为源图文件名（meta 中的 file），
// 供编辑器跳转到对应图片。
type PreviewGridImage struct {
	AssetKey string `json:"asset_key"`
	ImageID  string `json:"image_id"`
	File     string `json:"file"`
	Correct  bool   `json:"correct"`
}

// PreviewGrid 是一道网格题的预览数据。
type PreviewGrid struct {
	Images         []PreviewGridImage `json:"images"`
	CorrectNumbers []int              `json:"correct_numbers"`
}

// PreviewClick 是一道点击题的预览数据（含正确答案区域）。
type PreviewClick struct {
	AssetKey string        `json:"asset_key"`
	ImageID  string        `json:"image_id"`
	File     string        `json:"file"`
	Required int           `json:"required"`
	Regions  []core.Region `json:"regions"`
}

// PreviewResult 是题目预览的返回值：题面、图片资产和答案。
// answer 只存在于编辑器进程，线上 HTTP 接口从不返回。
type PreviewResult struct {
	Type      string        `json:"type"`
	Question  string        `json:"question"`
	Tag       string        `json:"tag"`
	ExpiresAt string        `json:"expires_at"`
	Grid      *PreviewGrid  `json:"grid,omitempty"`
	Click     *PreviewClick `json:"click,omitempty"`
}

// Preview 用单包索引、内存存储与线上渲染管线生成一道真题。
type Preview struct {
	store    *Store
	cfg      PreviewConfig
	assets   *core.MemoryAssetStore
	sessions *core.MemorySessionStore
	renderer *core.Renderer

	mu sync.Mutex
}

// NewPreview 构造预览器。assets/sessions 在编辑器进程内长期存活，
// 以便前端按 asset_key 取回预览图。
func NewPreview(store *Store, cfg PreviewConfig) *Preview {
	if cfg.TTL <= 0 {
		cfg.TTL = 2 * time.Minute
	}
	return &Preview{
		store:    store,
		cfg:      cfg,
		assets:   core.NewMemoryAssetStore(),
		sessions: core.NewMemorySessionStore(),
		renderer: core.NewRenderer(cfg.Render),
	}
}

// PreviewOptions 是预览参数。kind 可取 grid / click / 空（随机）；
// difficulty 为空时使用服务配置的难度；tag 为空时随机选择标签。
type PreviewOptions struct {
	Kind       string
	Difficulty string
	Tag        string
}

// Generate 为指定素材包生成一道题的预览。
func (p *Preview) Generate(packID string, opts PreviewOptions) (*PreviewResult, error) {
	kind := strings.TrimSpace(strings.ToLower(opts.Kind))
	switch kind {
	case "", "grid", "click", "random":
	default:
		return nil, fmt.Errorf("未知的挑战类型：%s", kind)
	}

	difficulty := core.Difficulty(strings.TrimSpace(strings.ToLower(opts.Difficulty)))
	switch difficulty {
	case "", core.DiffEasy, core.DiffMedium, core.DiffHard:
	default:
		return nil, fmt.Errorf("未知的难度：%s", opts.Difficulty)
	}

	dir, err := p.store.existingPackDir(packID)
	if err != nil {
		return nil, err
	}
	pack, err := core.LoadPackFromDir(packID, dir)
	if err != nil {
		return nil, fmt.Errorf("素材包还不能生成题目：%w", err)
	}
	idx, err := core.BuildIndexer([]core.Pack{*pack})
	if err != nil {
		return nil, fmt.Errorf("构建索引失败：%w", err)
	}

	service := &core.Service{
		Engine:          core.NewEngine(idx),
		SessionStore:    p.sessions,
		AssetStore:      p.assets,
		Renderer:        p.renderer,
		TTL:             p.cfg.TTL,
		MaxAttempts:     p.cfg.MaxAttempts,
		Difficulty:      p.cfg.Difficulty,
		MaxSourcePixels: p.cfg.MaxSourcePixels,
		GridWebPMethod:  p.cfg.GridWebPMethod,
		RenderQuality:   p.cfg.Render.Quality,
	}

	kindValue := core.ChallengeType(kind)
	if kind == "random" {
		kindValue = core.ChallengeRandom
	}
	resp, internal, err := service.NewChallengeForPreview(kindValue, difficulty, strings.TrimSpace(opts.Tag), core.VerifyContext{
		IP:        "127.0.0.1",
		UserAgent: "moetcha-editor",
		RequestID: "preview",
	})
	if err != nil {
		return nil, err
	}

	result := &PreviewResult{
		Type:      string(resp.Type),
		Question:  resp.Question,
		Tag:       internal.Tag,
		ExpiresAt: resp.ExpiresAt,
	}

	switch {
	case resp.Grid != nil && internal.Grid != nil:
		grid := &PreviewGrid{Images: make([]PreviewGridImage, 0, len(resp.Grid.Images))}
		for i, item := range resp.Grid.Images {
			correct := false
			file := ""
			if i < len(internal.Grid.Images) {
				correct = containsString(internal.Grid.CorrectImageIDs, internal.Grid.Images[i].ImageID)
				file = filepath.Base(internal.Grid.Images[i].Path)
			}
			if correct {
				grid.CorrectNumbers = append(grid.CorrectNumbers, i+1)
			}
			grid.Images = append(grid.Images, PreviewGridImage{
				AssetKey: item.AssetKey,
				ImageID:  item.ImageID,
				File:     file,
				Correct:  correct,
			})
		}
		result.Grid = grid
	case resp.Click != nil && internal.Click != nil:
		result.Click = &PreviewClick{
			AssetKey: resp.Click.Image.AssetKey,
			ImageID:  resp.Click.Image.ImageID,
			File:     filepath.Base(internal.Click.Image.Path),
			Required: resp.Click.Required,
			Regions:  internal.Click.Regions,
		}
	}

	return result, nil
}

// Asset 按 key 取回预览图字节（内存存储，TTL 与 CAPTCHA_TTL 一致）。
func (p *Preview) Asset(key string) (core.Asset, bool) {
	return p.assets.Get(key)
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
