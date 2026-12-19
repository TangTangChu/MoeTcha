package core

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"log/slog"
	"net"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"moetcha/core/render"
)

var (
	ErrRateLimited          = errors.New("访问过于频繁")
	ErrServiceUninitialized = errors.New("service 组件未初始化")
)

const (
	defaultMaxSourcePixels    = 16_000_000
	defaultGridConcurrencyMin = 1
)

type Service struct {
	Engine       *Engine
	SessionStore SessionStore
	AssetStore   AssetStore
	Renderer     *Renderer
	TTL          time.Duration
	MaxAttempts  int
	// Difficulty 初始难度；运行期可用 SetDifficulty 调整（控制台命令）。
	Difficulty Difficulty
	IPPolicy   IPPolicy
	Secure     SecurePolicy

	GridConcurrency int
	MaxSourcePixels int
	RenderQuality   int
	GridWebPMethod  int
	gridSem         chan struct{}
	gridSemOnce     sync.Once

	// TrustedNets 由 TRUSTED_NETWORKS 解析而来，命中者豁免传输层限制。
	TrustedNets []*net.IPNet

	// diffAtomic 是运行期难度的原子槽：SetDifficulty 写入，difficulty() 优先读它，
	// 未设置过（初始字段）时回落 Difficulty。
	diffAtomic atomic.Pointer[Difficulty]
}

// CurrentDifficulty 返回当前生效的难度（运行期调整过则为新值，否则为初始值）。
func (s *Service) CurrentDifficulty() Difficulty {
	if p := s.diffAtomic.Load(); p != nil {
		return *p
	}
	return s.Difficulty
}

// SetDifficulty 运行期调整验证码难度，立即对后续请求生效（serve 控制台命令）。
func (s *Service) SetDifficulty(d Difficulty) {
	s.diffAtomic.Store(&d)
}

type IPPolicy struct {
	Enabled      bool
	RequireMatch bool
	MaxActive    int
}

type SecurePolicy struct {
	RequireUserAgent     bool
	DeleteOnFailed       bool
	MaxAttemptsPerIP     int
	MaxAttemptsWindow    time.Duration
	MinVerifyInterval    time.Duration
	MaxFailRatio         float64
	FailRatioWindow      time.Duration
	RequireSameUserAgent bool
	Token                TokenPolicy
	RateLimit            RateLimitPolicy
}

type TokenPolicy struct {
	Enabled        bool
	TTL            time.Duration
	SingleUse      bool
	BindIP         bool
	BindUserAgent  bool
	BindSession    bool
	BindIPPrefix   int
	SigningKey     string
	SigningKeyNext string
	RotationGrace  time.Duration
}

type RateLimitPolicy struct {
	Enabled    bool
	PerIPQPS   int
	PerIPBurst int
	PerUAQPS   int
	PerUABurst int
	BlockTTL   time.Duration
	SoftReject bool
}

type Renderer struct {
	Pipeline *render.Pipeline
}

// NewRenderer 依据渲染配置构造 Renderer。
// NoiseEnabled=false 时返回空管线，Apply 为直通，产出干净高质量图；
// 开启噪声时才装配 NoiseObfuscator。
func NewRenderer(cfg RenderConfig) *Renderer {
	if !cfg.NoiseEnabled || cfg.NoiseDensity <= 0 {
		return &Renderer{Pipeline: render.NewPipeline()}
	}
	style := cfg.NoiseStyle
	if style == "" {
		style = render.NoiseStyleColor
	}
	return &Renderer{
		Pipeline: render.NewPipeline(render.NoiseObfuscator{
			Density: cfg.NoiseDensity,
			Seed:    cfg.NoiseSeed,
			Style:   style,
		}),
	}
}

type ChallengeResponse struct {
	SessionID string                `json:"session_id"`
	Type      ChallengeType         `json:"type"`
	Question  string                `json:"question"`
	ExpiresAt string                `json:"expires_at"`
	Grid      *GridChallengePublic  `json:"grid,omitempty"`
	Click     *ClickChallengePublic `json:"click,omitempty"`
	Token     string                `json:"token,omitempty"`
}

type GridChallengePublic struct {
	Images []GridItemPublic `json:"images"`
}

type GridItemPublic struct {
	ImageID  string `json:"image_id"`
	AssetKey string `json:"asset_key"`
}

type ClickChallengePublic struct {
	Image    ClickItemPublic `json:"image"`
	Required int             `json:"required,omitempty"` // 需点击的目标数量；0 表示全部
}

type ClickItemPublic struct {
	ImageID  string `json:"image_id"`
	AssetKey string `json:"asset_key"`
}

func (s *Service) NewChallenge(kind ChallengeType, ctx VerifyContext) (*ChallengeResponse, error) {
	return s.NewChallengeWithSpec(ChallengeSpec{Kind: kind}, ctx)
}

// NewChallengeWithSpec 按出题约束创建验证码会话；Difficulty 为空时回落当前难度。
func (s *Service) NewChallengeWithSpec(spec ChallengeSpec, ctx VerifyContext) (*ChallengeResponse, error) {
	resp, _, err := s.NewChallengeDetailedWithSpec(spec, ctx)
	return resp, err
}

// NewChallengeDetailedWithSpec 与 NewChallengeWithSpec 相同，但额外返回内部题目数据
// （正确答案、区域列表等），Difficulty 为空时回落当前难度。
// 仅供编辑器预览这类受信任的进程内调用，HTTP 层绝不可把它暴露给客户端。
func (s *Service) NewChallengeDetailedWithSpec(spec ChallengeSpec, ctx VerifyContext) (*ChallengeResponse, *ChallengeInternal, error) {
	if spec.Difficulty == "" {
		spec.Difficulty = s.CurrentDifficulty()
	}
	return s.newChallenge(spec, ctx)
}

func (s *Service) newChallenge(
	spec ChallengeSpec,
	ctx VerifyContext,
) (*ChallengeResponse, *ChallengeInternal, error) {
	if s.Engine == nil || s.SessionStore == nil || s.AssetStore == nil || s.Renderer == nil {
		return nil, nil, ErrServiceUninitialized
	}
	ctx.Trusted = s.trusted(ctx.IP)
	if err := s.checkRateLimit(ctx); err != nil {
		return nil, nil, err
	}

	chal, err := s.Engine.GenerateChallengeWithSpec(spec)
	if err != nil {
		return nil, nil, err
	}

	sessionID := RandomHex(16)
	if sessionID == "" {
		return nil, nil, fmt.Errorf("生成 session ID 失败")
	}

	now := time.Now()
	exp := now.Add(s.ttl())

	if s.IPPolicy.Enabled {
		if ctx.IP == "" {
			return nil, nil, fmt.Errorf("缺少 IP")
		}
		// 可信网络不限同 IP 并发会话数。
		if !ctx.Trusted && s.IPPolicy.MaxActive > 0 {
			if st, ok := s.SessionStore.(IPSessionTracker); ok {
				if err := st.ValidateActiveCount(ctx.IP, s.IPPolicy.MaxActive); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	if !ctx.Trusted && s.Secure.RequireUserAgent && ctx.UserAgent == "" {
		return nil, nil, fmt.Errorf("缺少 User-Agent")
	}

	session := ChallengeSession{
		ID:          sessionID,
		Challenge:   chal,
		CreatedAt:   now,
		ExpiresAt:   exp,
		Attempts:    0,
		MaxAttempts: s.maxAttempts(),
		IP:          ctx.IP,
		UserAgent:   ctx.UserAgent,
	}
	if err := s.SessionStore.Save(session); err != nil {
		return nil, nil, err
	}

	resp, err := s.buildResponse(chal, exp)
	if err != nil {
		_ = s.SessionStore.Delete(sessionID)
		return nil, nil, err
	}
	if s.Secure.Token.Enabled {
		if signer, ok := s.SessionStore.(TokenSigner); ok {
			token, err := signer.SignToken(sessionID, ctx, s.Secure.Token)
			if err != nil {
				_ = s.SessionStore.Delete(sessionID)
				return nil, nil, err
			}
			resp.Token = token
		}
	}
	resp.SessionID = sessionID
	resp.Type = chal.Type
	resp.Question = chal.Question
	resp.ExpiresAt = exp.Format(time.RFC3339)
	MetricsInstance.ChallengesGenerated.Add(1)
	if chal.Type == ChallengeClick {
		MetricsInstance.ChallengesClick.Add(1)
	} else {
		MetricsInstance.ChallengesGrid.Add(1)
	}
	slog.Info("challenge_created", "session_id", sessionID, "type", chal.Type, "tag", chal.Tag)
	return resp, chal, nil
}

// GenerateGridImage 生成带编号的单张 Grid WebP 图片，并将其作为临时 asset 保存。
func (s *Service) GenerateGridImage(req GridImageGenerateRequest, ctx VerifyContext) (*GridImageGenerateResult, error) {
	if s == nil || s.Engine == nil || s.AssetStore == nil {
		return nil, ErrServiceUninitialized
	}
	if err := s.checkRateLimit(ctx); err != nil {
		return nil, err
	}

	plan, err := s.Engine.buildGridImagePlan(req, s.CurrentDifficulty())
	if err != nil {
		return nil, err
	}

	sem := s.gridSemaphore()
	sem <- struct{}{}
	defer func() { <-sem }()

	maxPixels := s.maxSourcePixels()
	images := make([]image.Image, 0, len(plan.tiles))
	// 源图只加载与大小校验；渲染/干扰管线放到合成后一次性应用，
	// 避免对每张全分辨率源图跑一次噪声（合成后画布比所有源图总像素小得多）。
	for _, tile := range plan.tiles {
		img, err := render.LoadImage(tile.meta.Path)
		if err != nil {
			return nil, fmt.Errorf("加载 Grid 图片 %s 失败: %w", globalGridImageID(tile.meta), err)
		}
		if px := imagePixels(img); px > maxPixels {
			return nil, gridImageRequestError("源图 %s 像素数 %d 超过上限 %d", globalGridImageID(tile.meta), px, maxPixels)
		}
		images = append(images, img)
	}

	composed, placements, err := render.ComposeGrid(images, plan.render.compose)
	if err != nil {
		return nil, fmt.Errorf("合成 Grid 图片失败: %w", err)
	}

	if plan.render.applyRenderer && s.Renderer != nil && s.Renderer.Pipeline != nil {
		if processed, perr := s.Renderer.Pipeline.Apply(composed); perr == nil && processed != nil {
			composed = toRGBA(processed)
		}
	}

	method := s.gridWebPMethod(composed.Bounds().Dx() * composed.Bounds().Dy())
	encoded, contentType, err := render.EncodeImage(composed, plan.render.format, plan.render.quality, method)
	if err != nil {
		return nil, fmt.Errorf("编码 Grid 图片失败: %w", err)
	}

	now := time.Now()
	ttl := s.ttl()
	if plan.temporaryTTLSeconds > 0 {
		ttl = time.Duration(plan.temporaryTTLSeconds) * time.Second
	}
	expiresAt := now.Add(ttl)
	assetKey, err := s.AssetStore.Save(Asset{
		Bytes:     encoded,
		CreatedAt: now,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		return nil, fmt.Errorf("保存 Grid 临时图片失败: %w", err)
	}
	MetricsInstance.GridImagesGenerated.Add(1)

	result := &GridImageGenerateResult{
		ID:              RandomHex(16),
		AssetKey:        assetKey,
		ContentType:     contentType,
		CreatedAt:       now,
		ExpiresAt:       expiresAt,
		Tag:             plan.target.targets[0],
		TagDisplay:      plan.tagDisplay,
		Tags:            append([]string(nil), plan.target.targets...),
		Negate:          plan.target.negate,
		Question:        plan.question,
		Difficulty:      plan.difficulty,
		Seed:            plan.seed,
		ImageCount:      len(plan.tiles),
		CorrectCount:    len(plan.correctNumbers),
		CorrectNumbers:  append([]int(nil), plan.correctNumbers...),
		CorrectImageIDs: append([]string(nil), plan.correctImageIDs...),
		Width:           composed.Bounds().Dx(),
		Height:          composed.Bounds().Dy(),
		Rows:            plan.render.compose.Rows,
		Columns:         plan.render.compose.Columns,
		TileWidth:       plan.render.compose.TileWidth,
		TileHeight:      plan.render.compose.TileHeight,
		TileRadius:      plan.render.compose.TileRadius,
		Gap:             plan.render.compose.Gap,
		Padding:         plan.render.compose.Padding,
		Fit:             plan.render.compose.Fit,
		Background:      formatGridColor(plan.render.compose.Background),
		Format:          plan.render.format,
		Quality:         plan.render.quality,
		Shuffle:         plan.shuffle,
		ShowLabels:      plan.render.compose.ShowLabels,
		LabelScale:      plan.render.compose.LabelScale,
		LabelPosition:   plan.render.compose.LabelPosition,
		LabelColor:      formatGridColor(plan.render.compose.LabelForeground),
		LabelBackground: formatGridColor(plan.render.compose.LabelBackground),
		ApplyRenderer:   plan.render.applyRenderer,
		Tiles:           make([]GridImageGeneratedTile, 0, len(plan.tiles)),
	}
	if result.ID == "" {
		result.ID = assetKey
	}
	if len(plan.target.targets) > 1 {
		result.Match = plan.target.match
	}

	for i, tile := range plan.tiles {
		placement := placements[i]
		result.Tiles = append(result.Tiles, GridImageGeneratedTile{
			Number:    placement.Number,
			ImageID:   globalGridImageID(tile.meta),
			File:      tile.meta.File,
			Tags:      append([]string(nil), tile.meta.Tags...),
			Work:      tile.meta.Work,
			Character: tile.meta.Character,
			Correct:   tile.correct,
			X:         placement.X,
			Y:         placement.Y,
			Width:     placement.Width,
			Height:    placement.Height,
		})
	}
	return result, nil
}

func (s *Service) checkRateLimit(ctx VerifyContext) error {
	if s == nil || !s.Secure.RateLimit.Enabled || s.SessionStore == nil {
		return nil
	}
	if ctx.Trusted {
		return nil
	}
	if limiter, ok := s.SessionStore.(RateLimiter); ok {
		if !limiter.Allow(ctx, s.Secure.RateLimit) && !s.Secure.RateLimit.SoftReject {
			return ErrRateLimited
		}
	}
	return nil
}

// Verify 处理一次校验请求。
// 返回 (VerifyResult, nil) 表示请求已被正常判定，result.Solved 表示通过与否。
// 返回 (_, *VerifyError) 表示请求级失败（会话过期、限流、绑定校验不过等），
// 此时根本没进入判定，handler 据错误码映射 HTTP 状态码。
//
// 校验顺序：先 Get 一次会话供节流/绑定校验复用，再做全部请求级校验
// （IP/UA/限流/IP 反滥用/token），全部通过后才 IncrementAttempt 消耗本次尝试。
// 这样 token/IP/UA 不匹配等请求级失败不会烧掉合法用户的尝试次数
// （与 TokenVerifier 先校验绑定再消费单次 token 的思路一致）。
func (s *Service) Verify(sessionID string, grid *GridVerifyRequest, click *ClickVerifyRequest, ctx VerifyContext) (VerifyResult, error) {
	if sessionID == "" {
		return VerifyResult{}, NewVerifyError(CodeEmptySession, "session_id 为空")
	}

	ctx.Trusted = s.trusted(ctx.IP)

	// 取一次 session，供 MinVerifyInterval 与绑定校验复用（避免重复 Get）。
	ss, ok := s.SessionStore.Get(sessionID)
	if !ok {
		return VerifyResult{}, NewVerifyError(CodeSessionExpired, "会话不存在或已过期")
	}

	// MinVerifyInterval 节流“两次校验之间的最小间隔”。首次以 CreatedAt 为基准，
	// 重试以上一次尝试时间 LastAttemptAt 为基准。与 IncrementAttempt 非原子，
	// 但单次验证码流程天然串行，且有 MaxAttempts + 限流兜底，竞态可接受。
	if !ctx.Trusted && s.Secure.MinVerifyInterval > 0 {
		ref := ss.LastAttemptAt
		if ref.IsZero() {
			ref = ss.CreatedAt
		}
		if ref.Add(s.Secure.MinVerifyInterval).After(time.Now()) {
			return VerifyResult{}, NewVerifyError(CodeTooFast, "验证过快，请稍后再试")
		}
	}

	if !ctx.Trusted && s.IPPolicy.Enabled && s.IPPolicy.RequireMatch {
		if ctx.IP == "" || ss.IP == "" || ctx.IP != ss.IP {
			return VerifyResult{}, NewVerifyError(CodeIPMismatch, "IP 与签发时不一致")
		}
	}

	if !ctx.Trusted && (s.Secure.RequireUserAgent || s.Secure.RequireSameUserAgent) {
		if ctx.UserAgent == "" || ss.UserAgent == "" {
			return VerifyResult{}, NewVerifyError(CodeMissingUA, "缺少 User-Agent")
		}
		if s.Secure.RequireSameUserAgent && ctx.UserAgent != ss.UserAgent {
			return VerifyResult{}, NewVerifyError(CodeUAMismatch, "User-Agent 与签发时不一致")
		}
	}

	// IP 级反滥用（尝试次数/失败率/限流）：可信网络豁免。
	if !ctx.Trusted && s.Secure.MaxAttemptsPerIP > 0 && s.Secure.MaxAttemptsWindow > 0 {
		if tracker, ok := s.SessionStore.(IPAttemptTracker); ok {
			if !tracker.AllowAttempt(ctx.IP, s.Secure.MaxAttemptsPerIP, s.Secure.MaxAttemptsWindow) {
				return VerifyResult{}, NewVerifyError(CodeTooManyAttempts, "IP 尝试次数过多")
			}
		}
	}
	if !ctx.Trusted && s.Secure.MaxFailRatio > 0 && s.Secure.FailRatioWindow > 0 {
		if tracker, ok := s.SessionStore.(IPAttemptTracker); ok {
			if !tracker.AllowFailRatio(ctx.IP, s.Secure.MaxFailRatio, s.Secure.FailRatioWindow) {
				return VerifyResult{}, NewVerifyError(CodeHighFailRatio, "失败率过高")
			}
		}
	}
	if !ctx.Trusted && s.Secure.RateLimit.Enabled {
		if limiter, ok := s.SessionStore.(RateLimiter); ok {
			if !limiter.Allow(ctx, s.Secure.RateLimit) {
				if !s.Secure.RateLimit.SoftReject {
					return VerifyResult{}, NewVerifyError(CodeRateLimited, "访问过于频繁")
				}
			}
		}
	}
	if s.Secure.Token.Enabled {
		if verifier, ok := s.SessionStore.(TokenVerifier); ok {
			if err := verifier.VerifyToken(sessionID, ctx, s.Secure.Token); err != nil {
				slog.Warn("token_verify_failed", "request_id", ctx.RequestID, "session_id", sessionID, "error", err.Error())
				return VerifyResult{}, NewVerifyError(CodeTokenInvalid, "Token 无效或已过期")
			}
		}
	}

	// 所有请求级校验通过，现在才消耗本次尝试。
	// getLocked 会在 Attempts>=MaxAttempts 时删除 session 并返回 not found，
	// 所以这里 not found 涵盖“尝试次数耗尽”。
	ss, ok = s.SessionStore.IncrementAttempt(sessionID)
	if !ok {
		return VerifyResult{}, NewVerifyError(CodeSessionExpired, "会话不存在或已过期")
	}

	chal := ss.Challenge
	if chal == nil {
		return VerifyResult{}, NewVerifyError(CodeChallengeMissing, "challenge 缺失")
	}

	var result VerifyResult
	switch chal.Type {
	case ChallengeGrid:
		if grid == nil {
			return VerifyResult{}, NewVerifyError(CodeMissingGrid, "缺少 grid 请求体")
		}
		result = VerifyGrid(chal, *grid)
	case ChallengeClick:
		if click == nil {
			return VerifyResult{}, NewVerifyError(CodeMissingClick, "缺少 click 请求体")
		}
		result = VerifyClick(chal, *click)
	default:
		return VerifyResult{}, NewVerifyError(CodeUnknownType, "未知 challenge 类型")
	}

	if result.Solved {
		_ = s.SessionStore.Delete(sessionID)
		if tracker, ok := s.SessionStore.(IPAttemptTracker); ok {
			tracker.RecordOutcome(ctx.IP, true)
		}
		MetricsInstance.VerificationsOK.Add(1)
		slog.Info("verify_ok", "session_id", sessionID, "correct", result.Correct, "total", result.Total)
	} else {
		if tracker, ok := s.SessionStore.(IPAttemptTracker); ok {
			tracker.RecordOutcome(ctx.IP, false)
		}
		if s.Secure.DeleteOnFailed {
			_ = s.SessionStore.Delete(sessionID)
		}
		MetricsInstance.VerificationsFail.Add(1)
		// 越界点击坐标不进响应（防泄露），只写入日志便于排查。
		logArgs := []any{"session_id", sessionID, "type", string(chal.Type), "code", result.Code, "reason", result.Reason}
		if chal.Type == ChallengeClick && click != nil {
			logArgs = append(logArgs, "points", click.Points)
		} else if grid != nil {
			logArgs = append(logArgs, "selected", grid.ImageIDs)
		}
		slog.Info("verify_fail", logArgs...)
	}

	return result, nil
}

type VerifyContext struct {
	IP        string
	UserAgent string
	Token     string
	RequestID string
	// Trusted 标记本次请求来自可信网络，豁免传输层反滥用与绑定校验。
	Trusted bool
}

type IPSessionTracker interface {
	ValidateActiveCount(ip string, max int) error
}

type IPAttemptTracker interface {
	AllowAttempt(ip string, max int, window time.Duration) bool
	RecordOutcome(ip string, ok bool)
	AllowFailRatio(ip string, ratio float64, window time.Duration) bool
}

type TokenSigner interface {
	SignToken(sessionID string, ctx VerifyContext, policy TokenPolicy) (string, error)
}

type TokenVerifier interface {
	VerifyToken(sessionID string, ctx VerifyContext, policy TokenPolicy) error
}

type RateLimiter interface {
	Allow(ctx VerifyContext, policy RateLimitPolicy) bool
}

func (s *Service) buildResponse(chal *ChallengeInternal, exp time.Time) (*ChallengeResponse, error) {
	if chal == nil {
		return nil, fmt.Errorf("challenge 为空")
	}

	resp := &ChallengeResponse{}
	if chal.Type == ChallengeGrid && chal.Grid != nil {
		items := make([]GridItemPublic, 0, len(chal.Grid.Images))
		for _, it := range chal.Grid.Images {
			assetKey, err := s.renderAndStore(it.Path, exp)
			if err != nil {
				return nil, err
			}
			items = append(items, GridItemPublic{ImageID: it.ImageID, AssetKey: assetKey})
		}
		resp.Grid = &GridChallengePublic{Images: items}
		return resp, nil
	}

	if chal.Type == ChallengeClick && chal.Click != nil {
		assetKey, err := s.renderAndStore(chal.Click.Image.Path, exp)
		if err != nil {
			return nil, err
		}
		required := chal.Click.Required
		if required <= 0 {
			required = len(chal.Click.Regions)
		}
		resp.Click = &ClickChallengePublic{Image: ClickItemPublic{ImageID: chal.Click.Image.ImageID, AssetKey: assetKey}, Required: required}
		return resp, nil
	}

	return nil, fmt.Errorf("challenge 数据不完整")
}

func (s *Service) renderAndStore(path string, exp time.Time) (string, error) {
	img, err := render.LoadImage(path)
	if err != nil {
		return "", err
	}
	if s.Renderer != nil && s.Renderer.Pipeline != nil {
		img, err = s.Renderer.Pipeline.Apply(img)
		if err != nil {
			return "", err
		}
	}
	// 默认 effort 4（libwebp 默认值），与 /grid/generate 的 method 自适应同源。
	bytes, err := render.EncodeWebP(img, int(s.renderQuality()), 4)
	if err != nil {
		return "", err
	}
	asset := Asset{Bytes: bytes, CreatedAt: time.Now(), ExpiresAt: exp}
	return s.AssetStore.Save(asset)
}

func (s *Service) ttl() time.Duration {
	if s.TTL <= 0 {
		return 2 * time.Minute
	}
	return s.TTL
}

func (s *Service) maxAttempts() int {
	if s.MaxAttempts <= 0 {
		return 3
	}
	return s.MaxAttempts
}

func (s *Service) gridSemaphore() chan struct{} {
	s.gridSemOnce.Do(func() {
		n := s.GridConcurrency
		if n <= 0 {
			n = runtime.NumCPU()
		}
		if n < defaultGridConcurrencyMin {
			n = defaultGridConcurrencyMin
		}
		s.gridSem = make(chan struct{}, n)
	})
	return s.gridSem
}

func (s *Service) maxSourcePixels() int {
	if s.MaxSourcePixels > 0 {
		return s.MaxSourcePixels
	}
	return defaultMaxSourcePixels
}

// renderQuality 返回 /challenge 响应图的 WebP 编码质量。0 表示默认 80。
func (s *Service) renderQuality() float32 {
	q := s.RenderQuality
	if q <= 0 {
		q = 80
	}
	if q > 100 {
		q = 100
	}
	return float32(q)
}

// gridWebPMethod 返回 /grid/generate 的 libwebp effort 方法。
// s.GridWebPMethod>0 时直接使用（钳制到 1~6）；0 表示按合成图像素数自动选档：
// 小图用高质量档（4，反正快），中等图用平衡档（2），超大图用快速档（1），
// 避免大网格在 method=4 下编码耗时几秒。
func (s *Service) gridWebPMethod(pixels int) int {
	m := s.GridWebPMethod
	if m > 0 {
		if m > 6 {
			m = 6
		}
		return m
	}
	switch {
	case pixels <= 250_000:
		return 4
	case pixels <= 4_000_000:
		return 2
	default:
		return 1
	}
}

// toRGBA 将任意 image.Image 转为 *image.RGBA（合成后管线输出可能是非 RGBA）。
func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok {
		return r
	}
	b := img.Bounds()
	out := image.NewRGBA(b)
	draw.Draw(out, b, img, b.Min, draw.Src)
	return out
}

func imagePixels(img image.Image) int {
	b := img.Bounds()
	return b.Dx() * b.Dy()
}
