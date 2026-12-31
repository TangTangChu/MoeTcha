package http

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"moetcha/core"
)

type challengeRequest struct {
	Type       string `form:"type" doc:"默认为 random，服务端根据可用素材随机选择题型" enum:"grid,click,random"`
	Tag        string `form:"tag" doc:"单个标签、作品名或角色名"`
	Work       string `form:"work" doc:"按作品出题，仅限 Grid"`
	Character  string `form:"character" doc:"按角色出题，仅限 Grid"`
	Dimension  string `form:"dimension" doc:"从 tag_groups 中指定的分组随机选择目标，不能同时指定具体标签、作品或角色"`
	Tags       string `form:"tags" doc:"用英文逗号分隔多个目标，去重后最多 4 个"`
	Match      string `form:"match" doc:"与 tags 一起使用。any 表示匹配任意一项（默认），all 表示必须全部匹配" enum:"any,all"`
	Negate     bool   `form:"negate" doc:"设为 true 时出反向题，要求选出或点击不符合条件的部分。须先指定目标"`
	Difficulty string `form:"difficulty" doc:"仅对本次出题生效，省略时沿用服务端配置" enum:"easy,medium,hard"`
}

func (r *Router) handleChallenge(c *gin.Context) {
	if r.Service == nil {
		respondErr(c, http.StatusInternalServerError, CodeServiceUninitialized, "service 未初始化")
		return
	}

	var req challengeRequest
	_ = c.ShouldBindQuery(&req)

	spec, err := buildChallengeSpec(req)
	if err != nil {
		respondErr(c, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}

	ctx := core.VerifyContext{IP: resolveClientIP(c, r.IPResolve), UserAgent: c.GetHeader("User-Agent"), RequestID: requestIDOf(c)}
	resp, err := r.Service.NewChallengeWithSpec(spec, ctx)
	if err != nil {
		// 引擎侧参数错误可能携带「作品 X 不存在」这类素材库事实，细节只进日志，
		// 响应统一泛化，避免被用于枚举素材。
		if errors.Is(err, core.ErrInvalidChallengeParam) {
			core.Logger.Warn("challenge_param_rejected", "request_id", requestIDOf(c), "error", err.Error())
		}
		status, code, msg := classifyChallengeError(err)
		if status >= 500 {
			logInternalError(c, err)
		}
		if code == CodeRateLimited {
			applyRetryAfter(c, code, r.Service.Secure)
		}
		respondErr(c, status, code, msg)
		return
	}

	respondOK(c, http.StatusOK, resp)
}

// buildChallengeSpec 把查询参数组装为出题约束，完成取值校验与互斥约束检查；
// 引擎侧还会对素材可用性做二次校验（未知标签、空维度池等）。
func buildChallengeSpec(req challengeRequest) (core.ChallengeSpec, error) {
	var tags []string
	if strings.TrimSpace(req.Tags) != "" {
		tags = parseChallengeTagList(req.Tags)
		if len(tags) == 0 {
			return core.ChallengeSpec{}, fmt.Errorf("tags 不能为空")
		}
	}
	return newChallengeSpec(challengeSpecInput{
		Kind:       core.ChallengeType(strings.TrimSpace(req.Type)),
		Tag:        strings.TrimSpace(req.Tag),
		Work:       strings.TrimSpace(req.Work),
		Character:  strings.TrimSpace(req.Character),
		Dimension:  strings.TrimSpace(req.Dimension),
		Tags:       tags,
		Match:      strings.TrimSpace(req.Match),
		Negate:     req.Negate,
		Difficulty: strings.TrimSpace(req.Difficulty),
	})
}

// challengeSpecInput 是出题约束的原始输入，/challenge 的查询参数与编辑器预览的
// JSON 请求体都先落到这里，再由 newChallengeSpec 统一校验。
type challengeSpecInput struct {
	Kind       core.ChallengeType
	Tag        string
	Work       string
	Character  string
	Dimension  string
	Tags       []string
	Match      string
	Negate     bool
	Difficulty string
}

// newChallengeSpec 校验取值并检查互斥约束：目标参数 tag/work/character/tags 四选一，
// dimension 只在没有目标时可用，Click 侧不支持作品、角色与 all 匹配。
func newChallengeSpec(in challengeSpecInput) (core.ChallengeSpec, error) {
	spec := core.ChallengeSpec{
		Kind:      in.Kind,
		Tag:       in.Tag,
		Work:      in.Work,
		Character: in.Character,
		Dimension: in.Dimension,
		Tags:      in.Tags,
		Negate:    in.Negate,
	}

	switch d := strings.ToLower(in.Difficulty); d {
	case "":
	case "easy":
		spec.Difficulty = core.DiffEasy
	case "medium":
		spec.Difficulty = core.DiffMedium
	case "hard":
		spec.Difficulty = core.DiffHard
	default:
		return spec, fmt.Errorf("difficulty 必须为 easy / medium / hard")
	}

	switch m := strings.ToLower(in.Match); m {
	case "":
	case string(core.MatchAny):
		spec.Match = core.MatchAny
	case string(core.MatchAll):
		spec.Match = core.MatchAll
	default:
		return spec, fmt.Errorf("match 必须为 any / all")
	}

	if len(spec.Tags) > core.MaxChallengeTargets {
		return spec, fmt.Errorf("tags 最多 %d 个", core.MaxChallengeTargets)
	}

	explicit := 0
	if spec.Tag != "" {
		explicit++
	}
	if spec.Work != "" {
		explicit++
	}
	if spec.Character != "" {
		explicit++
	}
	if spec.Tags != nil {
		explicit++
	}
	if explicit > 1 {
		return spec, fmt.Errorf("tag、work、character、tags 只能四选一")
	}
	if spec.Match != "" && spec.Tags == nil {
		return spec, fmt.Errorf("match 需与 tags 搭配使用")
	}
	if spec.Dimension != "" && explicit > 0 {
		return spec, fmt.Errorf("dimension 不能与 tag/work/character/tags 同时使用")
	}
	if (spec.Work != "" || spec.Character != "") && spec.Kind == core.ChallengeClick {
		return spec, fmt.Errorf("click 不支持 work / character 出题")
	}
	if len(spec.Tags) > 1 && spec.Match == core.MatchAll && spec.Kind == core.ChallengeClick {
		return spec, fmt.Errorf("click 不支持 all 匹配")
	}
	if spec.Negate && explicit == 0 {
		return spec, fmt.Errorf("negate 需要指定 tag / work / character / tags")
	}
	return spec, nil
}

// parseChallengeTagList 拆分逗号分隔的目标标签，去空项与重复项，保持出现顺序。
func parseChallengeTagList(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out
}

// classifyChallengeError 区分限流（429）与普通请求错误（400），
// 内部错误回落 500 但只回显通用信息。
// 未知挑战类型回显的是客户端自己的 type 取值，无泄露风险，保留细节；
// 无效出题参数统一泛化——引擎错误信息含「作品 X 不存在」等素材库事实，
// 回显给客户端等于开放素材枚举，细节由 handler 写入服务端日志；
// 其余（素材缺失、无可用标签等）是服务端状态问题，归 500 INTERNAL 不回显细节。
func classifyChallengeError(err error) (status int, code, message string) {
	if errors.Is(err, core.ErrRateLimited) {
		return http.StatusTooManyRequests, CodeRateLimited, "访问过于频繁"
	}
	var ve *core.VerifyError
	if errors.As(err, &ve) {
		return verifyErrorStatus(ve.Code), ve.Code, ve.Message
	}
	if errors.Is(err, core.ErrUnknownChallengeType) {
		return http.StatusBadRequest, CodeBadRequest, err.Error()
	}
	if errors.Is(err, core.ErrInvalidChallengeParam) {
		return http.StatusBadRequest, CodeBadRequest, "出题约束无效或约束下没有可用素材"
	}
	if errors.Is(err, core.ErrServiceUninitialized) {
		return http.StatusInternalServerError, CodeServiceUninitialized, "服务组件未初始化"
	}
	return http.StatusInternalServerError, CodeInternal, "内部错误"
}
