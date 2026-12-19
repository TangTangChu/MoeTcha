package core

import (
	crand "crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

type Engine struct {
	// idx 用原子指针承载：控制台 reload 命令会整体替换索引，在途请求仍持有
	// 旧索引（它们已 Load 出指针），新请求立即看到新素材，无需加锁。
	idx atomic.Pointer[Indexer]
}

func NewEngine(idx *Indexer) *Engine {
	e := &Engine{}
	e.idx.Store(idx)
	return e
}

// SetIndexer 运行期整体替换索引（serve 控制台的 reload 命令）。
func (e *Engine) SetIndexer(idx *Indexer) {
	e.idx.Store(idx)
}

// Indexer 返回当前生效的索引。
func (e *Engine) Indexer() *Indexer {
	return e.idx.Load()
}

// newRNG 构造一个请求级 *rand.Rand，混入 crypto 熵避免高并发下纳秒种子碰撞。
func (e *Engine) newRNG() *rand.Rand {
	var b [8]byte
	_, _ = crand.Read(b[:])
	seed := int64(binary.BigEndian.Uint64(b[:]))
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	return rand.New(rand.NewSource(seed))
}

type ChallengeType string

const (
	ChallengeGrid   ChallengeType = "grid"
	ChallengeClick  ChallengeType = "click"
	ChallengeRandom ChallengeType = "random"
)

// ErrUnknownChallengeType 是 /challenge 传入未知 type 参数时的错误。
var ErrUnknownChallengeType = errors.New("未知挑战类型")

// ErrInvalidChallengeParam 表示 /challenge 的出题约束参数不合法或无可用素材
// （未知标签、空维度、复合条件无命中图片等）。HTTP 层映射为 400。
var ErrInvalidChallengeParam = errors.New("无效的出题参数")

// MatchMode 描述多标签出题的匹配语义：any 命中任一标签，all 需同时命中全部标签。
type MatchMode string

const (
	MatchAny MatchMode = "any"
	MatchAll MatchMode = "all"
)

// ChallengeSpec 汇总一次出题的全部可选约束，/challenge 与编辑器预览共用。
// 字段约束：Tag/Work/Character/Tags 互斥；Dimension 仅在未指定目标时生效（限定随机标签池）；
// Work 与 Character 仅 Grid 支持（Click 区域没有作品与角色维度）；
// Work/Character 与多标签 all 匹配仅 Grid 支持；Negate 反转目标语义（选出/点击不命中的部分）。
type ChallengeSpec struct {
	Kind       ChallengeType
	Difficulty Difficulty // 空值由 Service 回落当前难度

	Tag       string    // 单目标：内容标签或伪标签（作品名、角色名，经伪标签参与 Grid）
	Work      string    // 作品域出题（仅 Grid）
	Character string    // 角色域出题（仅 Grid）
	Dimension string    // 维度分组名，限定随机标签池
	Tags      []string  // 多目标复合出题（Grid 为图片集合；Click 为区域标签集合，仅 any）
	Match     MatchMode // Tags 的匹配语义，空值视为 any
	Negate    bool      // 反向题
}

// targets 返回显式目标列表；无显式目标时为空。
func (spec ChallengeSpec) targets() []string {
	switch {
	case spec.Work != "":
		return []string{spec.Work}
	case spec.Character != "":
		return []string{spec.Character}
	case len(spec.Tags) > 0:
		return spec.Tags
	case spec.Tag != "":
		return []string{spec.Tag}
	default:
		return nil
	}
}

// normalizedMatch 返回校验后的匹配语义。
func (spec ChallengeSpec) normalizedMatch() (MatchMode, error) {
	switch spec.Match {
	case "", MatchAny:
		return MatchAny, nil
	case MatchAll:
		return MatchAll, nil
	default:
		return "", fmt.Errorf("%w: match 必须为 any / all", ErrInvalidChallengeParam)
	}
}

type ChallengeInternal struct {
	Type     ChallengeType           `json:"type"`
	Question string                  `json:"question"`
	Tag      string                  `json:"tag"`
	Grid     *GridChallengeInternal  `json:"grid,omitempty"`
	Click    *ClickChallengeInternal `json:"click,omitempty"`
}

type GridChallengeInternal struct {
	Images          []GridItemInternal `json:"images"`
	CorrectImageIDs []string           `json:"correct_image_ids"`
}

type GridItemInternal struct {
	ImageID string `json:"image_id"`
	Path    string `json:"path"`
}

type ClickChallengeInternal struct {
	Image    ClickItemInternal `json:"image"`
	Regions  []Region          `json:"regions"`
	Required int               `json:"required,omitempty"` // 需点击的目标数量；0 视为全部（兼容旧数据）
}

type ClickItemInternal struct {
	ImageID string `json:"image_id"`
	Path    string `json:"path"`
}

// --- 公开入口 ---

func (e *Engine) GenerateChallenge(kind ChallengeType, diff Difficulty) (*ChallengeInternal, error) {
	return e.GenerateChallengeWithSpec(ChallengeSpec{Kind: kind, Difficulty: diff})
}

// GenerateChallengeForTag 与 GenerateChallenge 相同；tag 非空时只用该标签生成题目。
func (e *Engine) GenerateChallengeForTag(kind ChallengeType, diff Difficulty, tag string) (*ChallengeInternal, error) {
	return e.GenerateChallengeWithSpec(ChallengeSpec{Kind: kind, Difficulty: diff, Tag: tag})
}

// GenerateChallengeWithSpec 按约束出题，是 Grid/Click 全部出题路径的统一入口。
// 随机题型按约束下两侧的实际可用性选择：两侧可用时随机，只有一侧可用时用该侧。
func (e *Engine) GenerateChallengeWithSpec(spec ChallengeSpec) (*ChallengeInternal, error) {
	mode, err := spec.normalizedMatch()
	if err != nil {
		return nil, err
	}
	spec.Match = mode

	switch spec.Kind {
	case "", ChallengeRandom:
		gridOK, clickOK, err := e.specAvailability(spec)
		if err != nil {
			return nil, err
		}
		switch {
		case gridOK && clickOK:
			if e.newRNG().Intn(2) == 0 {
				return e.generateGridChallenge(spec)
			}
			return e.generateClickChallenge(spec)
		case gridOK:
			return e.generateGridChallenge(spec)
		case clickOK:
			return e.generateClickChallenge(spec)
		default:
			return nil, fmt.Errorf("%w: 约束下没有可用的 Grid 或 Click 素材", ErrInvalidChallengeParam)
		}
	case ChallengeGrid:
		// 显式指定题型时直接走生成路径，由其返回精确的参数错误。
		return e.generateGridChallenge(spec)
	case ChallengeClick:
		return e.generateClickChallenge(spec)
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnknownChallengeType, spec.Kind)
	}
}

// MaxChallengeTargets 是复合出题（tags）允许的最大目标数，题面可读性优先。
const MaxChallengeTargets = 4

// specAvailability 校验出题约束并评估 Grid/Click 两侧素材可用性（供随机题型分发）。
func (e *Engine) specAvailability(spec ChallengeSpec) (gridOK, clickOK bool, err error) {
	targets := spec.targets()
	if spec.Work != "" && !e.idx.Load().IsWork(spec.Work) {
		return false, false, fmt.Errorf("%w: 作品 %s 不存在", ErrInvalidChallengeParam, spec.Work)
	}
	if spec.Character != "" && !e.idx.Load().IsCharacter(spec.Character) {
		return false, false, fmt.Errorf("%w: 角色 %s 不存在", ErrInvalidChallengeParam, spec.Character)
	}
	if spec.Dimension != "" {
		if len(targets) > 0 {
			return false, false, fmt.Errorf("%w: dimension 不能与 tag/work/character/tags 同时使用", ErrInvalidChallengeParam)
		}
		if !e.idx.Load().HasDimension(spec.Dimension) {
			return false, false, fmt.Errorf("%w: 维度分组 %s 不存在", ErrInvalidChallengeParam, spec.Dimension)
		}
	}

	if len(targets) == 0 {
		pool, perr := e.gridTagPool(spec.Dimension)
		if perr != nil {
			return false, false, perr
		}
		gridOK = len(pool) > 0
		clickPool, cerr := e.clickTagPool(spec.Dimension)
		if cerr != nil {
			return false, false, cerr
		}
		clickOK = len(clickPool) > 0
		return gridOK, clickOK, nil
	}

	matching, complement := partitionGridImages(e.idx.Load().AllGridImages(), targets, spec.Match)
	// 保守门槛：两侧素材合计够出一道 ≥3 格的题，且否定题需要命中图充当干扰项。
	gridOK = len(matching) >= 1 && len(complement) >= 1 && len(matching)+len(complement) >= 3
	clickOK = e.clickSideAvailable(targets, spec.Negate)
	return gridOK, clickOK, nil
}

// --- Grid ---

func (e *Engine) GenerateGridChallenge(diff Difficulty) (*ChallengeInternal, error) {
	return e.generateGridChallenge(ChallengeSpec{Kind: ChallengeGrid, Difficulty: diff})
}

// GenerateGridChallengeForTag 生成 Grid 题目。tag 为空时随机选择标签。
func (e *Engine) GenerateGridChallengeForTag(diff Difficulty, tag string) (*ChallengeInternal, error) {
	return e.generateGridChallenge(ChallengeSpec{Kind: ChallengeGrid, Difficulty: diff, Tag: tag})
}

// generateGridChallenge 生成 Grid 题目，统一处理单标签、作品、复合(any/all)与否定出题：
// 目标命中集与补集二分后，否定题交换两侧角色，干扰项在未命中池内按难度挑相似度。
func (e *Engine) generateGridChallenge(spec ChallengeSpec) (*ChallengeInternal, error) {
	idx := e.idx.Load()
	rng := e.newRNG()

	targets := spec.targets()
	if err := e.validateGridTargets(targets, spec); err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		pool, err := e.gridTagPool(spec.Dimension)
		if err != nil {
			return nil, err
		}
		targets = []string{pool[rng.Intn(len(pool))]}
	}

	cfg := idx.GridConfigForTag(targets[0])
	matching, complement := partitionGridImages(idx.AllGridImages(), targets, spec.Match)

	correctPool, distractorPool := matching, complement
	if spec.Negate {
		correctPool, distractorPool = complement, matching
	}
	if len(correctPool) == 0 {
		return nil, fmt.Errorf("%w: 没有命中目标 %s 的 Grid 图片", ErrInvalidChallengeParam, strings.Join(targets, ","))
	}
	if spec.Negate && len(distractorPool) == 0 {
		return nil, fmt.Errorf("%w: 否定题需要至少一张命中目标的图片充当干扰项", ErrInvalidChallengeParam)
	}

	var correct []GridImageMeta
	var distractors []GridImageMeta
	var correctCount int

	if spec.Negate {
		// 否定题：沿用 [correct_min, correct_max] 区间决定干扰项（即目标命中图）数量，
		// 正确图补足到网格规模；任一侧素材不足时网格整体收缩。
		dCount := cfg.correctPickCount(rng)
		if cfg.Size > 0 && dCount > cfg.Size-1 {
			dCount = cfg.Size - 1
		}
		if dCount > len(distractorPool) {
			dCount = len(distractorPool)
		}
		if cfg.Size > 0 && len(correctPool) < cfg.Size-dCount {
			want := cfg.Size - len(correctPool)
			if want > len(distractorPool) {
				want = len(distractorPool)
			}
			if want > dCount {
				dCount = want
			}
		}
		correctCount = len(correctPool)
		if cfg.Size > 0 && correctCount > cfg.Size-dCount {
			correctCount = cfg.Size - dCount
		}
		if correctCount < 1 {
			return nil, fmt.Errorf("%w: 否定题可用的非目标图片不足", ErrInvalidChallengeParam)
		}
		correct = pickUniqueGrid(rng, correctPool, correctCount)
		distractors = pickUniqueGrid(rng, distractorPool, dCount)
	} else {
		correctCount = cfg.correctPickCount(rng)
		if correctCount > len(correctPool) {
			correctCount = len(correctPool)
		}
		if correctCount < 1 {
			correctCount = 1
		}
		// correctCount 不得超过 cfg.Size，否则 distGoal=Size-correctCount 为负，
		// 会让后续 distractors[:distGoal] 越界 panic（CorrectMax > Size 的错配场景）。
		if cfg.Size > 0 && correctCount > cfg.Size {
			correctCount = cfg.Size
		}

		correct = pickUniqueGrid(rng, correctPool, correctCount)
		similarSet := e.gridSimilarSet(targets, spec.Match)
		distGoal := cfg.Size - correctCount
		distractors = e.pickDistractorsFromPool(rng, distractorPool, distGoal, spec.Difficulty, similarSet)

		// 干扰图不足时，尝试增加正确图片数量补齐到 cfg.Size（在 correctMax 与候选数允许范围内）。
		// 注意方向：干扰不足时应 *增加* correctCount（让正确图填空），而不是减少——
		// 减少 correctCount 会让 distGoal 更大、缺口更深，得到更小的网格。
		correctLo := cfg.CorrectMin
		if correctLo <= 0 {
			correctLo = 1
		}
		correctHi := cfg.CorrectMax
		if correctHi < correctLo {
			correctHi = correctLo
		}
		maxCorrect := correctHi
		if maxCorrect > len(correctPool) {
			maxCorrect = len(correctPool)
		}
		if cfg.Size > 0 && maxCorrect > cfg.Size {
			maxCorrect = cfg.Size
		}
		for len(distractors) < distGoal && correctCount < maxCorrect {
			correctCount++
			distGoal = cfg.Size - correctCount
			correct = pickUniqueGrid(rng, correctPool, correctCount)
			distractors = e.pickDistractorsFromPool(rng, distractorPool, distGoal, spec.Difficulty, similarSet)
		}
		if len(distractors) > distGoal {
			distractors = distractors[:distGoal]
		}
	}

	total := correctCount + len(distractors)
	if total < 3 {
		return nil, fmt.Errorf("Grid 可用图片不足（至少需要 3 张），targets=%s total=%d", strings.Join(targets, ","), total)
	}

	final := make([]GridImageMeta, 0, total)
	final = append(final, correct...)
	final = append(final, distractors...)
	final = shuffleGrid(rng, final)

	// 为每张图片分配一个本次挑战内不透明的随机 ID，替代 "PackID:文件名"，
	// 避免向客户端泄露源文件名与素材包目录结构。同一张源图在本次挑战内
	// 映射到同一 opaque ID，使 /verify 的集合判等仍然成立。
	opaque := make(map[string]string, len(final))
	usedID := make(map[string]struct{}, len(final))
	newOpaqueID := func() string {
		for {
			id := RandomHex(8)
			if _, dup := usedID[id]; !dup {
				usedID[id] = struct{}{}
				return id
			}
		}
	}
	for _, img := range final {
		realID := img.PackID + ":" + img.ID
		if _, ok := opaque[realID]; !ok {
			opaque[realID] = newOpaqueID()
		}
	}

	items := make([]GridItemInternal, 0, len(final))
	for _, img := range final {
		items = append(items, GridItemInternal{
			ImageID: opaque[img.PackID+":"+img.ID],
			Path:    img.Path,
		})
	}

	correctIDs := make([]string, 0, len(correct))
	for _, img := range correct {
		correctIDs = append(correctIDs, opaque[img.PackID+":"+img.ID])
	}

	displays := make([]string, 0, len(targets))
	for _, t := range targets {
		displays = append(displays, idx.TagDisplay(t))
	}
	var question string
	if len(targets) > 1 || spec.Negate {
		question = buildGridMultiQuestion(displays, spec.Match, spec.Negate)
	} else {
		question = buildQuestion(cfg.Question, displays[0])
	}

	return &ChallengeInternal{
		Type:     ChallengeGrid,
		Question: question,
		Tag:      targets[0],
		Grid: &GridChallengeInternal{
			Images:          items,
			CorrectImageIDs: correctIDs,
		},
	}, nil
}

// validateGridTargets 校验 Grid 出题目标与维度约束。
func (e *Engine) validateGridTargets(targets []string, spec ChallengeSpec) error {
	if spec.Dimension != "" {
		if len(targets) > 0 {
			return fmt.Errorf("%w: dimension 不能与 tag/work/character/tags 同时使用", ErrInvalidChallengeParam)
		}
		if !e.idx.Load().HasDimension(spec.Dimension) {
			return fmt.Errorf("%w: 维度分组 %s 不存在", ErrInvalidChallengeParam, spec.Dimension)
		}
	}
	if len(targets) > MaxChallengeTargets {
		return fmt.Errorf("%w: 目标标签最多 %d 个", ErrInvalidChallengeParam, MaxChallengeTargets)
	}
	for _, t := range targets {
		if len(e.idx.Load().GetGridImagesByTag(t)) == 0 {
			return fmt.Errorf("%w: Grid 标签 %s 不存在或没有图片", ErrInvalidChallengeParam, t)
		}
	}
	return nil
}

// gridTagPool 返回随机出题的 Grid 标签池：未指定维度时为全部标签
// （含作品与角色伪标签），指定维度时收缩到该维度分组内。
func (e *Engine) gridTagPool(dimension string) ([]string, error) {
	tags := e.idx.Load().GetAllGridTags()
	if dimension == "" {
		if len(tags) == 0 {
			return nil, fmt.Errorf("没有可用的 Grid 标签")
		}
		return tags, nil
	}
	if !e.idx.Load().HasDimension(dimension) {
		return nil, fmt.Errorf("%w: 维度分组 %s 不存在", ErrInvalidChallengeParam, dimension)
	}
	pool := filterTagsInDimension(tags, e.idx.Load().DimensionTags(dimension))
	if len(pool) == 0 {
		return nil, fmt.Errorf("%w: 维度 %s 下没有可用的 Grid 标签", ErrInvalidChallengeParam, dimension)
	}
	return pool, nil
}

// filterTagsInDimension 取标签列表与维度分组的交集，保持原列表顺序。
func filterTagsInDimension(tags, dimension []string) []string {
	set := make(map[string]struct{}, len(dimension))
	for _, t := range dimension {
		set[t] = struct{}{}
	}
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if _, ok := set[t]; ok {
			out = append(out, t)
		}
	}
	return out
}

// gridSimilarSet 汇总干扰项挑选用的相似标签集合：各目标的生效相似标签取并集，
// 并纳入目标自身——all 匹配下补集里"只差一个标签"的图正是最有价值的近似干扰源，
// any 匹配下补集不含目标标签，纳入无副作用。
func (e *Engine) gridSimilarSet(targets []string, _ MatchMode) map[string]struct{} {
	set := make(map[string]struct{})
	for _, t := range targets {
		set[t] = struct{}{}
		for _, s := range e.idx.Load().SimilarTags(t) {
			set[s] = struct{}{}
		}
	}
	return set
}

// partitionGridImages 把全部 Grid 图按目标匹配语义二分为命中/补集两侧。
func partitionGridImages(images []GridImageMeta, targets []string, mode MatchMode) (matching, complement []GridImageMeta) {
	matchAll := mode == MatchAll && len(targets) > 1
	for _, img := range images {
		ok := matchesAnyGridTarget(img, targets)
		if matchAll {
			ok = matchesAllGridTargets(img, targets)
		}
		if ok {
			matching = append(matching, img)
		} else {
			complement = append(complement, img)
		}
	}
	return
}

// correctPickCount 在 [min, max] 内随机。
func (cfg GridConfig) correctPickCount(rng *rand.Rand) int {
	lo, hi := cfg.CorrectMin, cfg.CorrectMax
	if lo <= 0 {
		lo = 1
	}
	if hi < lo {
		hi = lo
	}
	if lo == hi {
		return lo
	}
	return lo + rng.Intn(hi-lo+1)
}

// pickDistractorsWithRNG 按难度为 /grid/generate 的随机选图挑选干扰项：
// 先剔除命中目标的图片，再按目标的生效相似集合区分相似/常规两类。
func (e *Engine) pickDistractorsWithRNG(rng *rand.Rand, target gridTarget, need int, diff Difficulty, all []GridImageMeta) []GridImageMeta {
	pool := make([]GridImageMeta, 0, len(all))
	for _, img := range all {
		if target.matches(img) {
			continue
		}
		pool = append(pool, img)
	}
	return e.pickDistractorsFromPool(rng, pool, need, diff, e.gridSimilarSet(target.targets, target.match))
}

// pickDistractorsFromPool 在给定干扰池内按难度挑选：easy 只用不相似项，
// medium 一半相似一半不相似，hard 尽量用相似项；任一侧不足时交叉补齐。
func (e *Engine) pickDistractorsFromPool(rng *rand.Rand, pool []GridImageMeta, need int, diff Difficulty, similarSet map[string]struct{}) []GridImageMeta {
	var similarPool, regularPool []GridImageMeta
	for _, img := range pool {
		if hasAnyGridTarget(img, similarSet) {
			similarPool = append(similarPool, img)
		} else {
			regularPool = append(regularPool, img)
		}
	}

	similarPool = shuffleGrid(rng, similarPool)
	regularPool = shuffleGrid(rng, regularPool)

	var out []GridImageMeta
	similarUsed, regularUsed := 0, 0
	appendPool := func(pool []GridImageMeta, used *int, n int) {
		if n <= 0 || *used >= len(pool) {
			return
		}
		available := pool[*used:]
		if n > len(available) {
			n = len(available)
		}
		out = append(out, available[:n]...)
		*used += n
	}

	switch diff {
	case DiffEasy:
		// 只用不相似的干扰项
		appendPool(regularPool, &regularUsed, need)
	case DiffMedium:
		// 一半相似一半不相似，缺一侧时从另一侧补齐。
		half := need / 2
		appendPool(similarPool, &similarUsed, half)
		appendPool(regularPool, &regularUsed, need-len(out))
	case DiffHard:
		// 尽量用相似的
		appendPool(similarPool, &similarUsed, need)
		appendPool(regularPool, &regularUsed, need-len(out))
	default:
		appendPool(regularPool, &regularUsed, need)
	}

	// 仍不够则从尚未使用的另一类补齐。
	if len(out) < need {
		appendPool(similarPool, &similarUsed, need-len(out))
	}
	if len(out) < need {
		appendPool(regularPool, &regularUsed, need-len(out))
	}

	return out
}

// matchesGridTarget 判断图片是否可作为目标的出题候选：内容标签命中，
// 或作品/角色字段命中（二者作为伪标签参与 Grid 出题）。
// 与索引的 gridTagIndex 构建谓词保持一致。
func matchesGridTarget(img GridImageMeta, tag string) bool {
	if hasTag(img.Tags, tag) {
		return true
	}
	return img.Work == tag || img.Character == tag
}

// hasAnyGridTarget 判断图片是否命中集合中的任一出题目标（内容标签、作品或角色）。
func hasAnyGridTarget(img GridImageMeta, targetSet map[string]struct{}) bool {
	for _, t := range img.Tags {
		if _, ok := targetSet[t]; ok {
			return true
		}
	}
	_, work := targetSet[img.Work]
	_, character := targetSet[img.Character]
	return work || character
}

func matchesAnyGridTarget(img GridImageMeta, targets []string) bool {
	for _, t := range targets {
		if matchesGridTarget(img, t) {
			return true
		}
	}
	return false
}

func matchesAllGridTargets(img GridImageMeta, targets []string) bool {
	for _, t := range targets {
		if !matchesGridTarget(img, t) {
			return false
		}
	}
	return true
}

// --- Click ---

func (e *Engine) GenerateClickChallenge(diff Difficulty) (*ChallengeInternal, error) {
	return e.generateClickChallenge(ChallengeSpec{Kind: ChallengeClick, Difficulty: diff})
}

// GenerateClickChallengeForTag 生成 Click 题目。tag 为空时随机选择标签。
func (e *Engine) GenerateClickChallengeForTag(diff Difficulty, tag string) (*ChallengeInternal, error) {
	return e.generateClickChallenge(ChallengeSpec{Kind: ChallengeClick, Difficulty: diff, Tag: tag})
}

// generateClickChallenge 生成 Click 题目。区域只有一个标签，多目标仅支持 any 语义
// （命中任一目标标签的区域都是点击目标）；否定题点击全部不命中的区域。
func (e *Engine) generateClickChallenge(spec ChallengeSpec) (*ChallengeInternal, error) {
	idx := e.idx.Load()
	rng := e.newRNG()

	if spec.Work != "" || spec.Character != "" {
		return nil, fmt.Errorf("%w: Click 不支持作品/角色域出题（区域标注没有作品与角色维度）", ErrInvalidChallengeParam)
	}

	targets := spec.targets()
	if err := e.validateClickTargets(targets, spec); err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		pool, err := e.clickTagPool(spec.Dimension)
		if err != nil {
			return nil, err
		}
		targets = []string{pool[rng.Intn(len(pool))]}
	}

	targetSet := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		targetSet[t] = struct{}{}
	}

	cfg := idx.ClickConfigForTag(targets[0])
	candidates := e.clickCandidatesByTargets(targets)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w: Click 标签 %s 没有候选图片", ErrInvalidChallengeParam, strings.Join(targets, ","))
	}

	matchingRegions := func(img ClickImageMeta) []Region {
		out := make([]Region, 0, len(img.Regions))
		for _, r := range img.Regions {
			if _, ok := targetSet[r.Tag]; ok {
				out = append(out, r)
			}
		}
		return out
	}
	nonMatchingRegions := func(img ClickImageMeta) []Region {
		out := make([]Region, 0, len(img.Regions))
		for _, r := range img.Regions {
			if _, ok := targetSet[r.Tag]; !ok {
				out = append(out, r)
			}
		}
		return out
	}

	pool := candidates
	switch {
	case spec.Negate:
		// 否定题要求图内同时存在命中与非命中区域，否则退化为"点击全部"或无目标可点。
		filtered := make([]ClickImageMeta, 0, len(candidates))
		for _, c := range candidates {
			if len(matchingRegions(c)) > 0 && len(nonMatchingRegions(c)) > 0 {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) == 0 {
			return nil, fmt.Errorf("%w: 否定题需要图内同时存在目标与非目标区域", ErrInvalidChallengeParam)
		}
		pool = filtered
	case cfg.Count > 0 && len(targets) == 1:
		// 配置了 Count 时优先选择匹配区域数 >= Count 的图片，避免题目数量与可见区域不符。
		filtered := make([]ClickImageMeta, 0, len(candidates))
		for _, c := range candidates {
			if len(matchingRegions(c)) >= cfg.Count {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) > 0 {
			pool = filtered
		}
	}

	img := pool[rng.Intn(len(pool))]

	var regions []Region
	if spec.Negate {
		regions = nonMatchingRegions(img)
	} else {
		regions = matchingRegions(img)
	}
	if len(regions) == 0 {
		return nil, fmt.Errorf("Click 图片中不存在目标 tag 的区域，targets=%s image=%s:%s", strings.Join(targets, ","), img.PackID, img.ID)
	}

	// 解析需点击数量。单目标非否定题沿用 pack 的 Count 配置（作者意图不被难度覆盖）；
	// 否定/复合题点击全部过滤后的区域，仅 easy 下减半并在题面揭示数量。
	packCountSet := len(targets) == 1 && cfg.Count > 0
	var required int
	var countForQuestion int
	switch {
	case packCountSet && cfg.Count <= len(regions):
		required = cfg.Count
		countForQuestion = cfg.Count
	case spec.Difficulty == DiffEasy && !packCountSet && len(regions) > 1:
		required = (len(regions) + 1) / 2 // ceil(half)
		countForQuestion = required       // 揭示具体数量
	default:
		required = len(regions)
		countForQuestion = 0 // 0 -> "所有"
	}

	displays := make([]string, 0, len(targets))
	for _, t := range targets {
		displays = append(displays, idx.TagDisplay(t))
	}
	var question string
	if spec.Negate || len(targets) > 1 {
		question = buildClickMultiQuestion(displays, spec.Negate, countForQuestion)
	} else {
		question = buildClickQuestion(cfg.Question, displays[0], countForQuestion)
	}

	return &ChallengeInternal{
		Type:     ChallengeClick,
		Question: question,
		Tag:      targets[0],
		Click: &ClickChallengeInternal{
			Image: ClickItemInternal{
				// 不透明随机 ID：click 仅按点击坐标判分，image_id 不参与验证，
				// 此处赋随机值仅为响应字段完整，同时避免泄露源文件名与素材包。
				ImageID: RandomHex(8),
				Path:    img.Path,
			},
			Regions:  regions,
			Required: required,
		},
	}, nil
}

// validateClickTargets 校验 Click 出题目标与维度约束。
func (e *Engine) validateClickTargets(targets []string, spec ChallengeSpec) error {
	if spec.Dimension != "" {
		if len(targets) > 0 {
			return fmt.Errorf("%w: dimension 不能与 tag/work/character/tags 同时使用", ErrInvalidChallengeParam)
		}
		if !e.idx.Load().HasDimension(spec.Dimension) {
			return fmt.Errorf("%w: 维度分组 %s 不存在", ErrInvalidChallengeParam, spec.Dimension)
		}
	}
	if len(targets) > MaxChallengeTargets {
		return fmt.Errorf("%w: 目标标签最多 %d 个", ErrInvalidChallengeParam, MaxChallengeTargets)
	}
	if len(targets) > 1 && spec.Match == MatchAll {
		return fmt.Errorf("%w: Click 区域只有单一标签，不支持 all 匹配", ErrInvalidChallengeParam)
	}
	for _, t := range targets {
		if len(e.idx.Load().GetClickImagesByTag(t)) == 0 {
			return fmt.Errorf("%w: Click 标签 %s 不存在或没有图片", ErrInvalidChallengeParam, t)
		}
	}
	return nil
}

// clickTagPool 返回随机出题的 Click 标签池，语义同 gridTagPool。
func (e *Engine) clickTagPool(dimension string) ([]string, error) {
	tags := e.idx.Load().GetAllClickTags()
	if dimension == "" {
		if len(tags) == 0 {
			return nil, fmt.Errorf("没有可用的 Click 标签")
		}
		return tags, nil
	}
	if !e.idx.Load().HasDimension(dimension) {
		return nil, fmt.Errorf("%w: 维度分组 %s 不存在", ErrInvalidChallengeParam, dimension)
	}
	pool := filterTagsInDimension(tags, e.idx.Load().DimensionTags(dimension))
	if len(pool) == 0 {
		return nil, fmt.Errorf("%w: 维度 %s 下没有可用的 Click 标签", ErrInvalidChallengeParam, dimension)
	}
	return pool, nil
}

// clickCandidatesByTargets 返回含至少一个目标标签区域的图片（并集去重，按全局 ID 排序）。
func (e *Engine) clickCandidatesByTargets(targets []string) []ClickImageMeta {
	idx := e.idx.Load()
	seen := make(map[string]struct{})
	var out []ClickImageMeta
	for _, t := range targets {
		for _, img := range idx.GetClickImagesByTag(t) {
			gid := globalImageID(img.PackID, img.ID)
			if _, ok := seen[gid]; ok {
				continue
			}
			seen[gid] = struct{}{}
			out = append(out, img)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return globalImageID(out[i].PackID, out[i].ID) < globalImageID(out[j].PackID, out[j].ID)
	})
	return out
}

// clickSideAvailable 判断约束下是否存在可用的 Click 图片（随机题型分发用）。
func (e *Engine) clickSideAvailable(targets []string, negate bool) bool {
	idx := e.idx.Load()
	targetSet := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		targetSet[t] = struct{}{}
	}
	seen := make(map[string]struct{})
	for _, t := range targets {
		for _, img := range idx.GetClickImagesByTag(t) {
			gid := globalImageID(img.PackID, img.ID)
			if _, ok := seen[gid]; ok {
				continue
			}
			seen[gid] = struct{}{}
			matching, nonMatching := 0, 0
			for _, r := range img.Regions {
				if _, ok := targetSet[r.Tag]; ok {
					matching++
				} else {
					nonMatching++
				}
			}
			if matching > 0 && (!negate || nonMatching > 0) {
				return true
			}
		}
	}
	return false
}

// --- 工具函数 ---

func buildQuestion(tmpl, display string) string {
	if tmpl == "" {
		tmpl = "请选出所有「{tag}」"
	}
	return strings.ReplaceAll(tmpl, "{tag}", display)
}

// buildClickQuestion 构造点击挑战的问题文案。
// {count} 占位符：count<=0 替换为「所有」，否则替换为「N 个」。
func buildClickQuestion(tmpl, display string, count int) string {
	if tmpl == "" {
		tmpl = "请点击图中{count}「{tag}」"
	}
	countStr := "所有"
	if count > 0 {
		countStr = fmt.Sprintf("%d个", count)
	}
	out := strings.ReplaceAll(tmpl, "{count}", countStr)
	return strings.ReplaceAll(out, "{tag}", display)
}

// buildGridMultiQuestion 构造复合/否定 Grid 题面（固定模板；pack 自定义模板只作用于单目标题）。
func buildGridMultiQuestion(displays []string, mode MatchMode, negate bool) string {
	switch {
	case negate && len(displays) == 1:
		return "请选出所有不是「" + displays[0] + "」的图片"
	case negate && mode == MatchAll:
		return "请选出所有未同时具有「" + strings.Join(displays, "」与「") + "」的图片"
	case negate:
		return "请选出所有既不是「" + strings.Join(displays, "」也不是「") + "」的图片"
	case mode == MatchAll:
		return "请选出所有「" + strings.Join(displays, "」且「") + "」的图片"
	default:
		return "请选出所有「" + strings.Join(displays, "」或「") + "」的图片"
	}
}

// buildClickMultiQuestion 构造复合/否定 Click 题面，{count} 语义与 buildClickQuestion 一致。
func buildClickMultiQuestion(displays []string, negate bool, count int) string {
	countStr := "所有"
	if count > 0 {
		countStr = fmt.Sprintf("%d个", count)
	}
	switch {
	case negate && len(displays) == 1:
		return "请点击图中" + countStr + "不是「" + displays[0] + "」的区域"
	case negate:
		return "请点击图中" + countStr + "既不是「" + strings.Join(displays, "」也不是「") + "」的区域"
	default:
		return "请点击图中" + countStr + "「" + strings.Join(displays, "」或「") + "」的区域"
	}
}

func hasTag(tags []string, target string) bool {
	for _, t := range tags {
		if t == target {
			return true
		}
	}
	return false
}

func shuffleGrid(rng *rand.Rand, in []GridImageMeta) []GridImageMeta {
	out := make([]GridImageMeta, len(in))
	copy(out, in)
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

func pickUniqueGrid(rng *rand.Rand, in []GridImageMeta, n int) []GridImageMeta {
	if n <= 0 {
		return nil
	}
	if n >= len(in) {
		return shuffleGrid(rng, in)
	}
	shuffled := shuffleGrid(rng, in)
	out := make([]GridImageMeta, n)
	copy(out, shuffled[:n])
	return out
}
