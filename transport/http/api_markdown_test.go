package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"moetcha/core"
)

func (d *apiDocs) markdown() []byte {
	var out bytes.Buffer
	out.WriteString("<!-- 由 go generate ./transport/http 自动生成，请勿直接编辑。 -->\n\n# MoeTcha API\n\n")
	out.WriteString("[验证码服务](#验证码服务) · [素材编辑器](#素材编辑器) · [错误码](#错误码) · [数据模型](#数据模型) · [OpenAPI JSON](docs/openapi.json)\n\n")
	out.WriteString("## 通用约定\n\n")
	out.WriteString("收到 JSON 响应后，先检查 `ok`。若为 `true`，从 `data` 读取结果。若为 `false`，`error.code` 给出错误码，`error.message` 说明原因。时间均采用 RFC 3339 格式。\n\n图片下载成功时，响应体是二进制数据。\n\n")
	out.WriteString("客户端可在请求头中设置 `X-Request-ID`，长度为 1–64 个字符，只允许英文字母、数字、短横线和下划线。若省略或格式不符，服务端会生成新标识。响应头中的值与 JSON 的 `request_id` 一致。\n\n收到 HTTP 429 时，可根据 `Retry-After` 判断应等待多少秒再试。未配置相应的限流窗口时，响应中没有该字段。\n\n")
	out.WriteString("验证码服务和素材编辑器都会设置响应头 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY` 和 `Referrer-Policy: no-referrer`。验证码服务还会设置 `Cache-Control: no-store`。\n\n`moetcha serve` 默认启用 CORS，允许任意来源，并以 HTTP 204 响应预检请求。生产环境请用 `CORS_ALLOWED_ORIGINS` 指定允许的来源。\n\n")

	tag := ""
	for _, r := range d.routes {
		item := d.spec.Paths.Value(r.path)
		op := item.GetOperation(r.methods[0])
		if tag != op.Tags[0] {
			tag = op.Tags[0]
			fmt.Fprintf(&out, "## %s\n\n", tag)
			if tag == serveTag {
				fmt.Fprintf(&out, "启动 `moetcha serve` 后，默认可通过 `%s` 访问。\n\n设置 `API_TOKENS` 后，调用网格合成或指标查询接口时，需在请求头中提供 `Authorization: Bearer <token>` 或 `X-API-Token: <token>`。若两者同时存在，服务端优先读取 `X-API-Token`。未设置 `API_TOKENS` 时，这两个接口无须鉴权。\n\n", d.spec.Servers[0].URL)
			} else {
				fmt.Fprintf(&out, "以下接口由独立运行的 `moetcha editor` 提供，默认地址为 `%s`。\n\n设置 `EDITOR_TOKEN` 后，每次请求都需要有效凭据。首次调用时请在 `X-Editor-Token` 请求头中提供令牌。校验通过后，编辑器会写入名为 `%s` 的 Cookie，有效期为 12 小时，属性为 `HttpOnly` 和 `SameSite=Strict`。此后浏览器加载图片等资源时可直接使用该 Cookie。\n\n", item.Servers[0].URL, editorTokenCookie)
			}
			out.WriteString("| 方法 | 路径 | 用途 |\n| --- | --- | --- |\n")
			for _, route := range d.routes {
				entry := d.spec.Paths.Value(route.path).GetOperation(route.methods[0])
				if entry.Tags[0] != tag {
					continue
				}
				method := route.methods[0]
				if len(route.methods) > 1 {
					method = "多种"
				}
				fmt.Fprintf(&out, "| %s | `%s` | [%s](#%s) |\n", method, route.path, entry.Summary, entry.OperationID)
			}
			out.WriteString("\n")
		}
		fmt.Fprintf(&out, "<a id=\"%s\"></a>\n\n### %s\n\n**%s** `%s`", op.OperationID, op.Summary, strings.Join(r.methods, " / "), r.path)
		if tag == serveTag && op.Security != nil {
			out.WriteString(" · 配置 `API_TOKENS` 后需鉴权")
		}
		fmt.Fprintf(&out, "\n\n%s\n\n", op.Description)
		if len(op.Parameters) > 0 {
			out.WriteString("| 参数 | 位置 | 类型 | 必填 | 说明 |\n| --- | --- | --- | --- | --- |\n")
			for _, param := range op.Parameters {
				p := param.Value
				fmt.Fprintf(&out, "| `%s` | %s | %s | %s | %s |\n", p.Name, p.In, typeLabel(p.Schema), yesNo(p.Required), p.Description)
			}
			out.WriteString("\n")
		}
		if op.RequestBody != nil {
			content := op.RequestBody.Value.Content
			if media := content["application/json"]; media != nil {
				fmt.Fprintf(&out, "请求体格式为 `application/json`，参数见 %s。\n\n", typeLabel(media.Schema))
				writeExamples(&out, "请求", media)
			} else {
				out.WriteString("请用 `multipart/form-data` 上传一张图片，字段名为 `file`（必填）。\n\n")
			}
		}
		out.WriteString("| HTTP 状态码 | 响应内容 |\n| --- | --- |\n")
		statuses := slices.Sorted(maps.Keys(op.Responses.Map()))
		for _, status := range statuses {
			resp := op.Responses.Value(status).Value
			desc := *resp.Description
			if strings.HasPrefix(status, "2") && len(resp.Content) > 0 {
				if success := resp.Content["application/json"]; success != nil {
					desc = "`data` 为 " + typeLabel(success.Schema.Value.Properties["data"])
				} else {
					desc = "图片数据（" + strings.Join(slices.Sorted(maps.Keys(resp.Content)), "、") + "）"
				}
			}
			fmt.Fprintf(&out, "| %s | %s |\n", status, desc)
		}
		out.WriteString("\n")
		for _, status := range statuses {
			if media := op.Responses.Value(status).Value.Content["application/json"]; media != nil {
				writeExamples(&out, "HTTP "+status+" 响应", media)
			}
		}
	}
	out.WriteString("## 错误码\n\n请求失败时，服务端按 [Failure](#failure) 格式返回错误信息。以下是会话过期时的 HTTP 410 响应。\n\n")
	writeJSON(&out, apiResponse{Error: &apiError{Code: core.CodeSessionExpired, Message: "会话不存在或已过期"}, RequestID: "a1b2c3d4", Timestamp: "2026-08-01T12:00:00Z"})
	out.WriteString("| error.code | HTTP | 含义 |\n| --- | --- | --- |\n")
	for _, name := range slices.Sorted(maps.Keys(requestErrors)) {
		entry := requestErrors[name]
		fmt.Fprintf(&out, "| `%s` | %d | %s |\n", name, entry.status, entry.message)
	}
	for _, name := range slices.Sorted(maps.Keys(verificationErrors)) {
		fmt.Fprintf(&out, "| `%s` | %d | %s |\n", name, verifyErrorStatus(name), verificationErrors[name])
	}
	out.WriteString("\n### 答案未通过\n\n若 HTTP 状态码为 200 且 `data.solved` 为 `false`，可按 `data.code` 查找原因。\n\n| data.code | 含义 |\n| --- | --- |\n")
	for _, name := range slices.Sorted(maps.Keys(unsolvedReasons)) {
		fmt.Fprintf(&out, "| `%s` | %s |\n", name, unsolvedReasons[name])
	}
	out.WriteString("\n## 数据模型\n\n最后一列标为“是”时，该字段在请求中必填，在响应中始终存在。其余各项取决于接口和题型。\n")
	for _, name := range slices.Sorted(maps.Keys(d.spec.Components.Schemas)) {
		s := d.spec.Components.Schemas[name].Value
		fmt.Fprintf(&out, "\n### %s\n\n| 字段 | 类型与说明 | 必填或始终返回 |\n| --- | --- | --- |\n", name)
		for _, key := range slices.Sorted(maps.Keys(s.Properties)) {
			field := s.Properties[key]
			label := typeLabel(field)
			if name == "VerifyResult" && key == "code" {
				label = "[答错原因](#答案未通过)"
			}
			if field.Value.Description != "" {
				label += " · " + field.Value.Description
			}
			fmt.Fprintf(&out, "| `%s` | %s | %s |\n", key, label, yesNo(slices.Contains(s.Required, key)))
		}
	}
	return out.Bytes()
}

func yesNo(b bool) string {
	if b {
		return "是"
	}
	return "否"
}

func typeLabel(ref *openapi3.SchemaRef) string {
	if ref.Ref != "" {
		name := strings.TrimPrefix(ref.Ref, schemaPrefix)
		return fmt.Sprintf("[%s](#%s)", name, strings.ToLower(name))
	}
	s := ref.Value
	if len(s.AnyOf) > 0 {
		return typeLabel(s.AnyOf[0]) + " 或 null"
	}
	if len(s.Enum) > 0 {
		var names []string
		for _, v := range s.Enum {
			names = append(names, fmt.Sprintf("`%v`", v))
		}
		return strings.Join(names, " / ")
	}
	if s.Items != nil {
		return typeLabel(s.Items) + " 数组"
	}
	if v := s.AdditionalProperties.Schema; v != nil {
		return "对象，值为 " + typeLabel(v)
	}
	if s.Format != "" {
		return s.Format
	}
	if s.Type == nil {
		return "任意 JSON 值"
	}
	return (*s.Type)[0]
}

func writeExamples(out *bytes.Buffer, kind string, media *openapi3.MediaType) {
	for _, name := range slices.Sorted(maps.Keys(media.Examples)) {
		title := kind + "示例"
		if len(media.Examples) > 1 {
			label := map[string]string{"Grid": "网格题", "Click": "点击题", "Correct": "答对", "Incorrect": "答错"}[name]
			if label == "" {
				label = name
			}
			title += " · " + label
		}
		fmt.Fprintf(out, "**%s**\n\n", title)
		writeJSON(out, media.Examples[name].Value.Value)
	}
}

func writeJSON(out *bytes.Buffer, value any) {
	out.WriteString("```json\n")
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		panic(err)
	}
	out.WriteString("```\n\n")
}
