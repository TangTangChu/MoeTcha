package core

import (
	"errors"
	"fmt"
	"image/color"
	"math"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	crand "crypto/rand"
	"encoding/binary"

	"moetcha/core/render"
)

const (
	defaultGeneratedTileSize = 160
	maxGeneratedImageCount   = 100
	maxGeneratedDimension    = 16384
	maxGeneratedPixels       = 64_000_000
	maxGeneratedTileRadius   = 256
)

// GridImageGenerateRequest 是 /grid/generate 与编辑器合成共用的请求体。
// 目标参数 tag / tags 二选一；显式选图参数（image_ids、correct_image_ids、
// distractor_image_ids）与随机选图互斥，exclude_image_ids 只作用于随机选图。
type GridImageGenerateRequest struct {
	Tag                 string     `json:"tag" doc:"单个标签、作品名或角色名"`
	Tags                []string   `json:"tags" doc:"去重后最多包含 4 个目标，不能与 tag 同时使用"`
	Match               string     `json:"match" doc:"与 tags 一起使用。any 表示匹配任意一项（默认），all 表示必须全部匹配" enum:"any,all"`
	Negate              bool       `json:"negate" doc:"设为 true 时，符合条件的图片用作干扰项。须指定 tag 或 tags"`
	Dimension           string     `json:"dimension" doc:"限定随机选取的范围。填入 tag_groups 中的组名，不能与 tag 或 tags 同时使用"`
	ExcludeImageIDs     []string   `json:"exclude_image_ids" doc:"随机选图时排除的图片 ID。不能与 image_ids、correct_image_ids 或 distractor_image_ids 同时使用"`
	ImageCount          int        `json:"image_count" doc:"图片总数，取值为 1–100。随机选图时默认沿用素材包配置"`
	Size                int        `json:"size" doc:"image_count 的别名。若两项都填，数值须一致"`
	CorrectCount        int        `json:"correct_count" doc:"正确图片的数量。随机选图时，默认按 correct_min 和 correct_max 确定数量。反向题用该区间决定干扰图的张数"`
	ImageIDs            []string   `json:"image_ids" doc:"按顺序列出全部图片，可填 pack_id:image_id 或单独填写 image_id。还须指定目标或正确答案"`
	CorrectImageIDs     []string   `json:"correct_image_ids" doc:"正确图片的 ID。若同时提供 image_ids，必须从该列表中选择"`
	CorrectNumbers      []int      `json:"correct_numbers" doc:"正确答案在 image_ids 中的序号，从 1 开始。若同时填写 correct_image_ids，两者须指向同一组图片"`
	DistractorImageIDs  []string   `json:"distractor_image_ids" doc:"指定部分干扰图，其余由服务端按难度补齐。不能与 image_ids 同时使用"`
	Difficulty          Difficulty `json:"difficulty" doc:"仅对本次出题生效，省略时沿用服务端配置" enum:"easy,medium,hard"`
	Rows                int        `json:"rows" doc:"网格行数。若未指定行列布局，服务端会尽量将图片排成正方形"`
	Columns             int        `json:"columns" doc:"列数"`
	Cols                int        `json:"cols" doc:"columns 的别名"`
	TileWidth           int        `json:"tile_width" doc:"单格宽度，16–2048 像素，默认 160"`
	TileHeight          int        `json:"tile_height" doc:"单格高度，16–2048 像素，默认 160"`
	TileRadius          int        `json:"tile_radius" doc:"圆角半径，默认 0。取值为 0–256 像素，且不能超过图块短边的一半"`
	Gap                 int        `json:"gap" doc:"图块间距，0–256 像素"`
	Padding             int        `json:"padding" doc:"外边距，0–512 像素"`
	Fit                 string     `json:"fit" doc:"缩放方式，默认 cover" enum:"cover,contain,stretch"`
	Background          string     `json:"background" doc:"背景色，可填 #RGB、#RGBA、#RRGGBB、#RRGGBBAA、black、white 或 transparent"`
	ShowLabels          *bool      `json:"show_labels" doc:"默认从 1 开始编号。设为 false 可隐藏编号"`
	LabelScale          int        `json:"label_scale" doc:"编号的缩放倍数，取值为 1–48。设为 0 时按图块尺寸自动调整"`
	LabelPosition       string     `json:"label_position" doc:"编号位置，默认 top_left" enum:"top_left,top_right,bottom_left,bottom_right,center"`
	LabelColor          string     `json:"label_color" doc:"编号文字颜色，格式同 background"`
	LabelBackground     string     `json:"label_background" doc:"编号底色，格式同 background"`
	Format              string     `json:"format" doc:"输出格式默认为 webp。导出 JPEG 时，编码器将透明区域合成到白色背景上" enum:"webp,png,jpeg"`
	Quality             int        `json:"quality" doc:"WebP 和 JPEG 的编码质量，取值为 1–100，默认 80。此项不影响 PNG"`
	Shuffle             *bool      `json:"shuffle" doc:"合成前默认打乱图片顺序。设为 false 可保留原有排列"`
	Seed                *int64     `json:"seed" doc:"用于复现选图的随机种子"`
	ApplyRenderer       *bool      `json:"apply_renderer" doc:"是否对整张合成图应用渲染和干扰效果，默认开启"`
	TemporaryTTLSeconds int        `json:"temporary_ttl_seconds" doc:"临时图片的有效期，取值为 0–86400 秒。设为 0 时沿用 CAPTCHA_TTL"`
}

type GridImageGeneratedTile struct {
	Number    int      `json:"number"`
	ImageID   string   `json:"image_id"`
	File      string   `json:"file"`
	Tags      []string `json:"tags"`
	Work      string   `json:"work,omitempty"`
	Character string   `json:"character,omitempty"`
	Correct   bool     `json:"correct"`
	X         int      `json:"x"`
	Y         int      `json:"y"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
}

type GridImageGenerateResult struct {
	ID              string                   `json:"id"`
	AssetKey        string                   `json:"asset_key"`
	AssetURL        string                   `json:"asset_url"`
	ContentType     string                   `json:"content_type"`
	CreatedAt       time.Time                `json:"created_at"`
	ExpiresAt       time.Time                `json:"expires_at"`
	Tag             string                   `json:"tag"`
	TagDisplay      string                   `json:"tag_display"`
	Tags            []string                 `json:"tags"`
	Match           MatchMode                `json:"match,omitempty"`
	Negate          bool                     `json:"negate"`
	Question        string                   `json:"question"`
	Difficulty      Difficulty               `json:"difficulty"`
	Seed            int64                    `json:"seed"`
	ImageCount      int                      `json:"image_count"`
	CorrectCount    int                      `json:"correct_count"`
	CorrectNumbers  []int                    `json:"correct_numbers"`
	CorrectImageIDs []string                 `json:"correct_image_ids"`
	Width           int                      `json:"width"`
	Height          int                      `json:"height"`
	Rows            int                      `json:"rows"`
	Columns         int                      `json:"columns"`
	TileWidth       int                      `json:"tile_width"`
	TileHeight      int                      `json:"tile_height"`
	TileRadius      int                      `json:"tile_radius"`
	Gap             int                      `json:"gap"`
	Padding         int                      `json:"padding"`
	Fit             string                   `json:"fit"`
	Background      string                   `json:"background"`
	Format          string                   `json:"format"`
	Quality         int                      `json:"quality"`
	Shuffle         bool                     `json:"shuffle"`
	ShowLabels      bool                     `json:"show_labels"`
	LabelScale      int                      `json:"label_scale"`
	LabelPosition   string                   `json:"label_position"`
	LabelColor      string                   `json:"label_color"`
	LabelBackground string                   `json:"label_background"`
	ApplyRenderer   bool                     `json:"apply_renderer"`
	Tiles           []GridImageGeneratedTile `json:"tiles"`
}

type GridImageRequestError struct {
	message string
}

func (e *GridImageRequestError) Error() string {
	return e.message
}

func IsGridImageRequestError(err error) bool {
	var target *GridImageRequestError
	return errors.As(err, &target)
}

func gridImageRequestError(format string, args ...any) error {
	return &GridImageRequestError{message: fmt.Sprintf(format, args...)}
}

type gridImagePlanTile struct {
	meta    GridImageMeta
	correct bool
}

// gridTarget 是一次合成的目标判定：多目标按 any / all 归并，negate 对结果取反。
// 与 /challenge 的出题语义一致，作品与角色经伪标签同样可以充当目标。
type gridTarget struct {
	targets []string
	match   MatchMode
	negate  bool
}

func (t gridTarget) matches(img GridImageMeta) bool {
	ok := matchesAnyGridTarget(img, t.targets)
	if t.match == MatchAll && len(t.targets) > 1 {
		ok = matchesAllGridTargets(img, t.targets)
	}
	if t.negate {
		return !ok
	}
	return ok
}

// label 返回用于错误信息的目标描述。
func (t gridTarget) label() string {
	return strings.Join(t.targets, ", ")
}

// question 按与 /challenge 相同的规则构造题面：单目标沿用 pack 模板，
// 复合与否定题使用内置模板。
func (t gridTarget) question(cfg GridConfig, idx *Indexer) string {
	displays := make([]string, 0, len(t.targets))
	for _, target := range t.targets {
		displays = append(displays, idx.TagDisplay(target))
	}
	if len(displays) > 1 || t.negate {
		return buildGridMultiQuestion(displays, t.match, t.negate)
	}
	return buildQuestion(cfg.Question, displays[0])
}

type gridRenderOptions struct {
	compose       render.GridComposeOptions
	format        string
	quality       int
	applyRenderer bool
	ttlSeconds    int
}

type gridImagePlan struct {
	target              gridTarget
	tagDisplay          string
	question            string
	difficulty          Difficulty
	seed                int64
	tiles               []gridImagePlanTile
	correctNumbers      []int
	correctImageIDs     []string
	render              gridRenderOptions
	shuffle             bool
	temporaryTTLSeconds int
}

func (e *Engine) buildGridImagePlan(req GridImageGenerateRequest, defaultDifficulty Difficulty) (*gridImagePlan, error) {
	if e == nil || e.idx.Load() == nil {
		return nil, fmt.Errorf("grid engine 未初始化")
	}
	if req.ImageCount < 0 || req.Size < 0 || req.CorrectCount < 0 {
		return nil, gridImageRequestError("image_count、size、correct_count 不能为负数")
	}
	if len(req.ImageIDs) > maxGeneratedImageCount ||
		len(req.CorrectImageIDs) > maxGeneratedImageCount ||
		len(req.DistractorImageIDs) > maxGeneratedImageCount ||
		len(req.ExcludeImageIDs) > maxGeneratedImageCount ||
		len(req.CorrectNumbers) > maxGeneratedImageCount {
		return nil, gridImageRequestError("图片列表长度不能超过 %d", maxGeneratedImageCount)
	}
	if len(req.ImageIDs) > 0 && len(req.DistractorImageIDs) > 0 {
		return nil, gridImageRequestError("image_ids 与 distractor_image_ids 不能同时使用")
	}
	explicitSelection := len(req.ImageIDs) > 0 || len(req.CorrectImageIDs) > 0 || len(req.DistractorImageIDs) > 0
	if len(req.ExcludeImageIDs) > 0 && explicitSelection {
		return nil, gridImageRequestError(
			"exclude_image_ids 只作用于随机选图，不能与 image_ids、correct_image_ids、distractor_image_ids 同用",
		)
	}

	seed := mixSeed(req.Seed)
	rng := rand.New(rand.NewSource(seed))

	explicitImages, err := e.resolveGridImageIDs(req.ImageIDs)
	if err != nil {
		return nil, err
	}
	explicitCorrect, err := e.resolveGridImageIDs(req.CorrectImageIDs)
	if err != nil {
		return nil, err
	}
	explicitDistractors, err := e.resolveGridImageIDs(req.DistractorImageIDs)
	if err != nil {
		return nil, err
	}
	excluded := make(map[string]struct{}, len(req.ExcludeImageIDs))
	for _, raw := range req.ExcludeImageIDs {
		img, err := e.resolveGridImageID(strings.TrimSpace(raw))
		if err != nil {
			return nil, err
		}
		excluded[globalGridImageID(img)] = struct{}{}
	}
	if len(req.CorrectNumbers) > 0 {
		if len(explicitImages) == 0 {
			return nil, gridImageRequestError("correct_numbers 只能与 image_ids 一起使用")
		}
		numberCorrect, err := imagesAtNumbers(explicitImages, req.CorrectNumbers)
		if err != nil {
			return nil, err
		}
		if len(explicitCorrect) > 0 && !sameGridImageSet(explicitCorrect, numberCorrect) {
			return nil, gridImageRequestError("correct_numbers 与 correct_image_ids 指向的图片不一致")
		}
		explicitCorrect = numberCorrect
	}

	target, cfg, err := e.resolveGridTarget(req, explicitCorrect, rng)
	if err != nil {
		return nil, err
	}
	imageCount, err := resolveRequestedImageCount(req, cfg.Size, len(explicitImages))
	if err != nil {
		return nil, err
	}
	if imageCount < 1 || imageCount > maxGeneratedImageCount {
		return nil, gridImageRequestError("image_count 必须在 1~%d，当前=%d", maxGeneratedImageCount, imageCount)
	}

	difficulty := req.Difficulty
	if difficulty == "" {
		difficulty = defaultDifficulty
	}
	if difficulty == "" {
		difficulty = DiffEasy
	}
	if difficulty != DiffEasy && difficulty != DiffMedium && difficulty != DiffHard {
		return nil, gridImageRequestError("difficulty 必须为 easy / medium / hard")
	}

	shuffle := true
	if req.Shuffle != nil {
		shuffle = *req.Shuffle
	}

	var chosen []GridImageMeta
	var correctSet map[string]struct{}
	if len(explicitImages) > 0 {
		chosen = explicitImages
		correctSet, err = validateExplicitGridImages(target, chosen, explicitCorrect, req.CorrectCount)
		if err != nil {
			return nil, err
		}
	} else {
		chosen, correctSet, err = e.selectGeneratedGridImages(
			rng,
			target,
			imageCount,
			req.CorrectCount,
			cfg,
			difficulty,
			explicitCorrect,
			explicitDistractors,
			excluded,
		)
		if err != nil {
			return nil, err
		}
	}

	if shuffle {
		chosen = shuffleGrid(rng, chosen)
	}

	rows, columns, err := resolveGridLayout(imageCount, req.Rows, req.Columns, req.Cols)
	if err != nil {
		return nil, err
	}
	renderOptions, err := normalizeGridRenderOptions(req, rows, columns)
	if err != nil {
		return nil, err
	}

	tiles := make([]gridImagePlanTile, 0, len(chosen))
	correctNumbers := make([]int, 0, len(correctSet))
	correctImageIDs := make([]string, 0, len(correctSet))
	for i, img := range chosen {
		id := globalGridImageID(img)
		_, correct := correctSet[id]
		tiles = append(tiles, gridImagePlanTile{meta: img, correct: correct})
		if correct {
			correctNumbers = append(correctNumbers, i+1)
			correctImageIDs = append(correctImageIDs, id)
		}
	}

	idx := e.idx.Load()
	return &gridImagePlan{
		target:              target,
		tagDisplay:          idx.TagDisplay(target.targets[0]),
		question:            target.question(cfg, idx),
		difficulty:          difficulty,
		seed:                seed,
		tiles:               tiles,
		correctNumbers:      correctNumbers,
		correctImageIDs:     correctImageIDs,
		render:              renderOptions,
		shuffle:             shuffle,
		temporaryTTLSeconds: renderOptions.ttlSeconds,
	}, nil
}

// resolveGridTarget 解析并校验出题目标：tag / tags 二选一，match=all 需要 tags，
// dimension 只在没有目标时限定随机池，negate 需要显式目标。
// 未指定目标时依次回落：由正确图片的共同目标推导、报错（显式给了 image_ids）、随机选取。
func (e *Engine) resolveGridTarget(
	req GridImageGenerateRequest,
	explicitCorrect []GridImageMeta,
	rng *rand.Rand,
) (gridTarget, GridConfig, error) {
	idx := e.idx.Load()
	target := gridTarget{negate: req.Negate}
	switch mode := strings.ToLower(strings.TrimSpace(req.Match)); mode {
	case "", string(MatchAny):
		target.match = MatchAny
	case string(MatchAll):
		target.match = MatchAll
	default:
		return target, GridConfig{}, gridImageRequestError("match 必须为 any / all")
	}

	tag := strings.TrimSpace(req.Tag)
	if tag != "" && len(req.Tags) > 0 {
		return target, GridConfig{}, gridImageRequestError("tag 与 tags 只能二选一")
	}
	if tag != "" {
		target.targets = []string{tag}
	} else {
		seen := make(map[string]struct{}, len(req.Tags))
		for _, raw := range req.Tags {
			item := strings.TrimSpace(raw)
			if item == "" {
				continue
			}
			if _, dup := seen[item]; dup {
				continue
			}
			seen[item] = struct{}{}
			target.targets = append(target.targets, item)
		}
	}
	if len(target.targets) > MaxChallengeTargets {
		return target, GridConfig{}, gridImageRequestError("tags 最多 %d 个", MaxChallengeTargets)
	}
	if target.match == MatchAll && len(req.Tags) == 0 {
		return target, GridConfig{}, gridImageRequestError("match=all 需与 tags 搭配使用")
	}
	dimension := strings.TrimSpace(req.Dimension)
	if dimension != "" {
		if len(target.targets) > 0 {
			return target, GridConfig{}, gridImageRequestError("dimension 不能与 tag / tags 同时使用")
		}
		if !idx.HasDimension(dimension) {
			return target, GridConfig{}, gridImageRequestError("维度分组 %s 不存在", dimension)
		}
	}
	if target.negate && len(target.targets) == 0 {
		return target, GridConfig{}, gridImageRequestError("negate 需要指定 tag 或 tags")
	}

	switch {
	case len(target.targets) > 0:
	case len(explicitCorrect) > 0:
		inferred, err := commonGridTarget(explicitCorrect)
		if err != nil {
			return target, GridConfig{}, err
		}
		target.targets = []string{inferred}
	case len(req.ImageIDs) > 0:
		return target, GridConfig{}, gridImageRequestError(
			"使用 image_ids 时必须提供 tag、tags、correct_image_ids 或 correct_numbers",
		)
	default:
		pool, err := e.gridTagPool(dimension)
		if err != nil {
			return target, GridConfig{}, gridImageRequestError("%v", err)
		}
		target.targets = []string{pool[rng.Intn(len(pool))]}
	}
	return target, idx.GridConfigForTag(target.targets[0]), nil
}

func (e *Engine) selectGeneratedGridImages(
	rng *rand.Rand,
	target gridTarget,
	imageCount int,
	requestedCorrectCount int,
	cfg GridConfig,
	difficulty Difficulty,
	explicitCorrect []GridImageMeta,
	explicitDistractors []GridImageMeta,
	excluded map[string]struct{},
) ([]GridImageMeta, map[string]struct{}, error) {
	correctCount := requestedCorrectCount
	if len(explicitCorrect) > 0 {
		if correctCount > 0 && correctCount != len(explicitCorrect) {
			return nil, nil, gridImageRequestError(
				"correct_count=%d 与 correct_image_ids 数量=%d 不一致",
				correctCount,
				len(explicitCorrect),
			)
		}
		correctCount = len(explicitCorrect)
	}
	if correctCount == 0 {
		if target.negate {
			// 否定题沿用正确数区间决定干扰项（目标命中图）数量，与 /challenge 的否定题一致。
			distractors := cfg.correctPickCount(rng)
			if distractors > imageCount-1 {
				distractors = imageCount - 1
			}
			correctCount = imageCount - distractors
		} else {
			correctCount = cfg.correctPickCount(rng)
			if correctCount > imageCount {
				correctCount = imageCount
			}
		}
	}
	if correctCount < 1 || correctCount > imageCount {
		return nil, nil, gridImageRequestError("correct_count 必须在 1~image_count，当前=%d", correctCount)
	}
	distractorCount := imageCount - correctCount

	selected := make(map[string]struct{}, imageCount)
	correct := make([]GridImageMeta, 0, correctCount)
	for _, img := range explicitCorrect {
		id := globalGridImageID(img)
		if !target.matches(img) {
			return nil, nil, gridImageRequestError("正确图片 %s 未命中目标 %s", id, target.label())
		}
		if _, exists := selected[id]; exists {
			return nil, nil, gridImageRequestError("图片重复: %s", id)
		}
		selected[id] = struct{}{}
		correct = append(correct, img)
	}

	correctCandidates := filterExcludedGridImages(e.targetCandidates(target), excluded)
	availableCorrect := filterUnselectedGridImages(correctCandidates, selected)
	needCorrect := correctCount - len(correct)
	if len(availableCorrect) < needCorrect {
		return nil, nil, gridImageRequestError(
			"目标 %s 的正确图片不足：需要 %d，可用 %d",
			target.label(),
			correctCount,
			len(correct)+len(availableCorrect),
		)
	}
	for _, img := range pickUniqueGrid(rng, availableCorrect, needCorrect) {
		id := globalGridImageID(img)
		selected[id] = struct{}{}
		correct = append(correct, img)
	}

	if len(explicitDistractors) > distractorCount {
		return nil, nil, gridImageRequestError(
			"distractor_image_ids 数量 %d 超过所需干扰项数量 %d",
			len(explicitDistractors),
			distractorCount,
		)
	}
	distractors := make([]GridImageMeta, 0, distractorCount)
	for _, img := range explicitDistractors {
		id := globalGridImageID(img)
		if target.matches(img) {
			return nil, nil, gridImageRequestError("干扰图片 %s 命中目标 %s", id, target.label())
		}
		if _, exists := selected[id]; exists {
			return nil, nil, gridImageRequestError("图片重复: %s", id)
		}
		selected[id] = struct{}{}
		distractors = append(distractors, img)
	}

	availableAll := filterExcludedGridImages(filterUnselectedGridImages(e.idx.Load().AllGridImages(), selected), excluded)
	needDistractors := distractorCount - len(distractors)
	pickedDistractors := e.pickDistractorsWithRNG(rng, target, needDistractors, difficulty, availableAll)
	if len(pickedDistractors) < needDistractors {
		return nil, nil, gridImageRequestError(
			"Grid 干扰图片不足：需要 %d，可用 %d，目标=%s",
			distractorCount,
			len(distractors)+len(pickedDistractors),
			target.label(),
		)
	}
	distractors = append(distractors, pickedDistractors...)

	correctSet := make(map[string]struct{}, len(correct))
	for _, img := range correct {
		correctSet[globalGridImageID(img)] = struct{}{}
	}
	chosen := make([]GridImageMeta, 0, imageCount)
	chosen = append(chosen, correct...)
	chosen = append(chosen, distractors...)
	return chosen, correctSet, nil
}

// targetCandidates 返回满足目标的全部图片：单目标非否定时直接走标签索引，
// 复合、all 匹配与否定判定需要逐图求值。
func (e *Engine) targetCandidates(target gridTarget) []GridImageMeta {
	idx := e.idx.Load()
	if !target.negate && len(target.targets) == 1 {
		return idx.GetGridImagesByTag(target.targets[0])
	}
	all := idx.AllGridImages()
	out := make([]GridImageMeta, 0, len(all))
	for _, img := range all {
		if target.matches(img) {
			out = append(out, img)
		}
	}
	return out
}

func (e *Engine) resolveGridImageIDs(ids []string) ([]GridImageMeta, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	resolved := make([]GridImageMeta, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, gridImageRequestError("image id 不能为空")
		}
		img, err := e.resolveGridImageID(id)
		if err != nil {
			return nil, err
		}
		canonical := globalGridImageID(img)
		if _, exists := seen[canonical]; exists {
			return nil, gridImageRequestError("图片重复: %s", canonical)
		}
		seen[canonical] = struct{}{}
		resolved = append(resolved, img)
	}
	return resolved, nil
}

func (e *Engine) resolveGridImageID(id string) (GridImageMeta, error) {
	if img, ok := e.idx.Load().GetGridImage(id); ok {
		return img, nil
	}
	if strings.Contains(id, ":") {
		return GridImageMeta{}, gridImageRequestError("Grid 图片不存在: %s", id)
	}
	matches := e.idx.Load().GetGridImagesByBareID(id)
	if len(matches) == 0 {
		return GridImageMeta{}, gridImageRequestError("Grid 图片不存在: %s", id)
	}
	if len(matches) > 1 {
		return GridImageMeta{}, gridImageRequestError("Grid 图片 ID 不唯一，请使用 pack:image 格式: %s", id)
	}
	return matches[0], nil
}

func resolveRequestedImageCount(req GridImageGenerateRequest, configured, explicitCount int) (int, error) {
	if req.ImageCount < 0 || req.Size < 0 {
		return 0, gridImageRequestError("image_count 和 size 不能为负数")
	}
	if req.ImageCount > 0 && req.Size > 0 && req.ImageCount != req.Size {
		return 0, gridImageRequestError("image_count 与 size 不一致")
	}
	requested := req.ImageCount
	if requested == 0 {
		requested = req.Size
	}
	if explicitCount > 0 {
		if requested > 0 && requested != explicitCount {
			return 0, gridImageRequestError("image_count=%d 与 image_ids 数量=%d 不一致", requested, explicitCount)
		}
		return explicitCount, nil
	}
	if requested > 0 {
		return requested, nil
	}
	if configured > 0 {
		return configured, nil
	}
	return 9, nil
}

func validateExplicitGridImages(
	target gridTarget,
	images []GridImageMeta,
	explicitCorrect []GridImageMeta,
	requestedCorrectCount int,
) (map[string]struct{}, error) {
	imageSet := make(map[string]GridImageMeta, len(images))
	for _, img := range images {
		imageSet[globalGridImageID(img)] = img
	}

	correctSet := make(map[string]struct{})
	if len(explicitCorrect) > 0 {
		for _, img := range explicitCorrect {
			id := globalGridImageID(img)
			if _, exists := imageSet[id]; !exists {
				return nil, gridImageRequestError("正确图片 %s 不在 image_ids 中", id)
			}
			correctSet[id] = struct{}{}
		}
	} else {
		for _, img := range images {
			if target.matches(img) {
				correctSet[globalGridImageID(img)] = struct{}{}
			}
		}
	}

	if len(correctSet) == 0 {
		return nil, gridImageRequestError("image_ids 中没有命中目标 %s 的正确图片", target.label())
	}
	if requestedCorrectCount > 0 && requestedCorrectCount != len(correctSet) {
		return nil, gridImageRequestError(
			"correct_count=%d 与实际正确图片数量=%d 不一致",
			requestedCorrectCount,
			len(correctSet),
		)
	}

	for _, img := range images {
		id := globalGridImageID(img)
		_, markedCorrect := correctSet[id]
		switch {
		case markedCorrect && !target.matches(img):
			return nil, gridImageRequestError("正确图片 %s 未命中目标 %s", id, target.label())
		case !markedCorrect && target.matches(img):
			return nil, gridImageRequestError("干扰图片 %s 也命中了目标 %s", id, target.label())
		}
	}
	return correctSet, nil
}

func imagesAtNumbers(images []GridImageMeta, numbers []int) ([]GridImageMeta, error) {
	seen := make(map[int]struct{}, len(numbers))
	out := make([]GridImageMeta, 0, len(numbers))
	for _, number := range numbers {
		if number < 1 || number > len(images) {
			return nil, gridImageRequestError("correct_numbers 中的编号 %d 超出 1~%d", number, len(images))
		}
		if _, exists := seen[number]; exists {
			return nil, gridImageRequestError("correct_numbers 包含重复编号: %d", number)
		}
		seen[number] = struct{}{}
		out = append(out, images[number-1])
	}
	return out, nil
}

func sameGridImageSet(a, b []GridImageMeta) bool {
	if len(a) != len(b) {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, img := range a {
		set[globalGridImageID(img)] = struct{}{}
	}
	for _, img := range b {
		if _, ok := set[globalGridImageID(img)]; !ok {
			return false
		}
	}
	return true
}

// commonGridTarget 由正确图片推导目标：取它们的共同出题目标，优先内容标签，
// 其次角色，最后作品；同一层级取字典序最小者。
func commonGridTarget(images []GridImageMeta) (string, error) {
	if len(images) == 0 {
		return "", gridImageRequestError("无法从空的正确图片列表推导目标")
	}
	first := images[0]
	tiers := [][]string{first.Tags}
	if name := strings.TrimSpace(first.Character); name != "" {
		tiers = append(tiers, []string{name})
	}
	for _, tier := range tiers {
		common := make(map[string]struct{}, len(tier))
		for _, name := range tier {
			if strings.TrimSpace(name) != "" {
				common[name] = struct{}{}
			}
		}
		for _, img := range images[1:] {
			for target := range common {
				if !matchesGridTarget(img, target) {
					delete(common, target)
				}
			}
		}
		if len(common) > 0 {
			return smallestKey(common), nil
		}
	}
	work := strings.TrimSpace(first.Work)
	for _, img := range images[1:] {
		if work == "" || img.Work != work {
			work = ""
			break
		}
	}
	if work != "" {
		return work, nil
	}
	return "", gridImageRequestError("correct_image_ids 没有共同目标（标签、角色或作品），请显式指定 tag")
}

func smallestKey(set map[string]struct{}) string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys[0]
}

func filterUnselectedGridImages(images []GridImageMeta, selected map[string]struct{}) []GridImageMeta {
	out := make([]GridImageMeta, 0, len(images))
	for _, img := range images {
		if _, exists := selected[globalGridImageID(img)]; !exists {
			out = append(out, img)
		}
	}
	return out
}

func filterExcludedGridImages(images []GridImageMeta, excluded map[string]struct{}) []GridImageMeta {
	if len(excluded) == 0 {
		return images
	}
	out := make([]GridImageMeta, 0, len(images))
	for _, img := range images {
		if _, exists := excluded[globalGridImageID(img)]; !exists {
			out = append(out, img)
		}
	}
	return out
}

func globalGridImageID(img GridImageMeta) string {
	if img.PackID == "" {
		return img.ID
	}
	return img.PackID + ":" + img.ID
}

func resolveGridLayout(imageCount, rows, columns, colsAlias int) (int, int, error) {
	if columns > 0 && colsAlias > 0 && columns != colsAlias {
		return 0, 0, gridImageRequestError("columns 与 cols 不一致")
	}
	if columns == 0 {
		columns = colsAlias
	}
	if rows < 0 || columns < 0 {
		return 0, 0, gridImageRequestError("rows 和 columns 不能为负数")
	}
	if rows > maxGeneratedImageCount || columns > maxGeneratedImageCount {
		return 0, 0, gridImageRequestError("rows/columns 不能超过 %d", maxGeneratedImageCount)
	}

	switch {
	case rows > 0 && columns > 0:
		capacity := int64(rows) * int64(columns)
		if capacity < int64(imageCount) {
			return 0, 0, gridImageRequestError("rows*columns=%d 小于 image_count=%d", capacity, imageCount)
		}
	case rows > 0:
		columns = int(math.Ceil(float64(imageCount) / float64(rows)))
	case columns > 0:
		rows = int(math.Ceil(float64(imageCount) / float64(columns)))
	default:
		rows = int(math.Ceil(math.Sqrt(float64(imageCount))))
		columns = int(math.Ceil(float64(imageCount) / float64(rows)))
	}

	if rows < 1 || columns < 1 || rows > maxGeneratedImageCount || columns > maxGeneratedImageCount {
		return 0, 0, gridImageRequestError("rows/columns 不合法: %dx%d", rows, columns)
	}
	return rows, columns, nil
}

func normalizeGridRenderOptions(
	req GridImageGenerateRequest,
	rows, columns int,
) (gridRenderOptions, error) {
	tileWidth := req.TileWidth
	if tileWidth == 0 {
		tileWidth = defaultGeneratedTileSize
	}
	tileHeight := req.TileHeight
	if tileHeight == 0 {
		tileHeight = defaultGeneratedTileSize
	}
	if tileWidth < 16 || tileWidth > 2048 || tileHeight < 16 || tileHeight > 2048 {
		return gridRenderOptions{}, gridImageRequestError("tile_width/tile_height 必须在 16~2048")
	}
	if req.Gap < 0 || req.Gap > 256 || req.Padding < 0 || req.Padding > 512 {
		return gridRenderOptions{}, gridImageRequestError("gap 必须在 0~256，padding 必须在 0~512")
	}
	tileMin := tileWidth
	if tileHeight < tileMin {
		tileMin = tileHeight
	}
	if req.TileRadius < 0 || req.TileRadius > maxGeneratedTileRadius || req.TileRadius*2 > tileMin {
		return gridRenderOptions{}, gridImageRequestError("tile_radius 必须在 0~%d（不超过 tile 短边的一半）", min(maxGeneratedTileRadius, tileMin/2))
	}

	fit := strings.ToLower(strings.TrimSpace(req.Fit))
	if fit == "" {
		fit = render.GridFitCover
	}
	if fit != render.GridFitCover && fit != render.GridFitContain && fit != render.GridFitStretch {
		return gridRenderOptions{}, gridImageRequestError("fit 必须为 cover / contain / stretch")
	}

	showLabels := true
	if req.ShowLabels != nil {
		showLabels = *req.ShowLabels
	}
	labelScale := req.LabelScale
	if labelScale == 0 {
		// 未显式指定时按 tile 尺寸自动缩放，避免大 tile 上编号过小。
		labelScale = autoLabelScale(tileMin)
	}
	if labelScale < 1 || labelScale > 48 {
		return gridRenderOptions{}, gridImageRequestError("label_scale 必须在 1~48（0=自动按 tile 尺寸）")
	}
	labelPosition := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(req.LabelPosition), "-", "_"))
	if labelPosition == "" {
		labelPosition = render.LabelTopLeft
	}
	switch labelPosition {
	case render.LabelTopLeft, render.LabelTopRight, render.LabelBottomLeft, render.LabelBottomRight, render.LabelCenter:
	default:
		return gridRenderOptions{}, gridImageRequestError(
			"label_position 必须为 top_left / top_right / bottom_left / bottom_right / center",
		)
	}

	background, err := parseGridColor(req.Background, color.RGBA{R: 242, G: 242, B: 242, A: 255})
	if err != nil {
		return gridRenderOptions{}, gridImageRequestError("background: %v", err)
	}
	labelColor, err := parseGridColor(req.LabelColor, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	if err != nil {
		return gridRenderOptions{}, gridImageRequestError("label_color: %v", err)
	}
	labelBackground, err := parseGridColor(req.LabelBackground, color.RGBA{R: 0, G: 0, B: 0, A: 190})
	if err != nil {
		return gridRenderOptions{}, gridImageRequestError("label_background: %v", err)
	}

	width64 := int64(req.Padding)*2 + int64(columns)*int64(tileWidth) + int64(columns-1)*int64(req.Gap)
	height64 := int64(req.Padding)*2 + int64(rows)*int64(tileHeight) + int64(rows-1)*int64(req.Gap)
	if width64 <= 0 || height64 <= 0 || width64 > maxGeneratedDimension || height64 > maxGeneratedDimension {
		return gridRenderOptions{}, gridImageRequestError(
			"生成图片尺寸超限: %dx%d，单边最大 %d",
			width64,
			height64,
			maxGeneratedDimension,
		)
	}
	if width64*height64 > maxGeneratedPixels {
		return gridRenderOptions{}, gridImageRequestError(
			"生成图片像素数超限: %d，最大 %d",
			width64*height64,
			maxGeneratedPixels,
		)
	}

	format, err := render.NormalizeFormat(req.Format)
	if err != nil {
		return gridRenderOptions{}, gridImageRequestError("format 必须为 webp / png / jpeg")
	}
	quality := req.Quality
	if quality == 0 {
		quality = 80
	}
	if quality < 1 || quality > 100 {
		return gridRenderOptions{}, gridImageRequestError("quality 必须在 1~100")
	}
	applyRenderer := true
	if req.ApplyRenderer != nil {
		applyRenderer = *req.ApplyRenderer
	}
	if req.TemporaryTTLSeconds < 0 || req.TemporaryTTLSeconds > 86400 {
		return gridRenderOptions{}, gridImageRequestError("temporary_ttl_seconds 必须在 0~86400（0 使用默认 TTL）")
	}

	return gridRenderOptions{
		compose: render.GridComposeOptions{
			Rows:            rows,
			Columns:         columns,
			TileWidth:       tileWidth,
			TileHeight:      tileHeight,
			TileRadius:      req.TileRadius,
			Gap:             req.Gap,
			Padding:         req.Padding,
			Fit:             fit,
			Background:      background,
			ShowLabels:      showLabels,
			LabelScale:      labelScale,
			LabelPosition:   labelPosition,
			LabelForeground: labelColor,
			LabelBackground: labelBackground,
		},
		format:        format,
		quality:       quality,
		applyRenderer: applyRenderer,
		ttlSeconds:    req.TemporaryTTLSeconds,
	}, nil
}

func parseGridColor(value string, fallback color.RGBA) (color.RGBA, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		return fallback, nil
	}
	switch value {
	case "black":
		return color.RGBA{A: 255}, nil
	case "white":
		return color.RGBA{R: 255, G: 255, B: 255, A: 255}, nil
	case "transparent":
		return color.RGBA{}, nil
	}
	if !strings.HasPrefix(value, "#") {
		return color.RGBA{}, fmt.Errorf("颜色必须是 #RGB、#RGBA、#RRGGBB 或 #RRGGBBAA")
	}
	hex := strings.TrimPrefix(value, "#")
	if len(hex) == 3 || len(hex) == 4 {
		expanded := strings.Builder{}
		for _, r := range hex {
			expanded.WriteRune(r)
			expanded.WriteRune(r)
		}
		hex = expanded.String()
	}
	if len(hex) != 6 && len(hex) != 8 {
		return color.RGBA{}, fmt.Errorf("颜色长度不合法")
	}
	parsed, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return color.RGBA{}, fmt.Errorf("颜色值不合法")
	}
	if len(hex) == 6 {
		return color.RGBA{
			R: uint8(parsed >> 16),
			G: uint8(parsed >> 8),
			B: uint8(parsed),
			A: 255,
		}, nil
	}
	return color.RGBA{
		R: uint8(parsed >> 24),
		G: uint8(parsed >> 16),
		B: uint8(parsed >> 8),
		A: uint8(parsed),
	}, nil
}

func formatGridColor(value color.RGBA) string {
	return fmt.Sprintf("#%02x%02x%02x%02x", value.R, value.G, value.B, value.A)
}

// autoLabelScale 按 tile 短边推导编号缩放系数：让数字高度约占 tile 短边的 13%
// （与 160px 默认 tile + label_scale=3 的观感一致），随 tile 变大自动放大。
// 数字字形为 5×7 位图，每单位 scale 令字形高度为 7*scale。
func autoLabelScale(tileMin int) int {
	if tileMin <= 0 {
		return 3
	}
	s := tileMin / 53
	if s < 3 {
		s = 3
	}
	if s > 48 {
		s = 48
	}
	return s
}

// mixSeed 在未显式指定 seed 时混入 crypto 熵，避免高并发下纳秒种子碰撞导致选图重复。
func mixSeed(seed *int64) int64 {
	if seed != nil {
		return *seed
	}
	var b [8]byte
	_, _ = crand.Read(b[:])
	s := int64(binary.BigEndian.Uint64(b[:]))
	if s == 0 {
		s = time.Now().UnixNano()
	}
	return s
}
