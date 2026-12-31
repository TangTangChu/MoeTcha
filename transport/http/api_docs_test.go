package http

import (
	"bytes"
	"encoding/json"
	"flag"
	"maps"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3gen"
	"github.com/gin-gonic/gin"
	"moetcha/core"
	"moetcha/editor"
)

//go:generate go test . -run=^TestAPIDocs$ -count=1 -update-api

var updateAPI = flag.Bool("update-api", false, "重新生成 API.md 和 docs/openapi.json")

const (
	serveTag     = "验证码服务"
	editorTag    = "素材编辑器"
	schemaPrefix = "#/components/schemas/"
)

type documentedRoute struct {
	path    string
	methods []string
}

type apiDocs struct {
	t      *testing.T
	spec   *openapi3.T
	routes []documentedRoute
}

func TestAPIDocs(t *testing.T) {
	serve := NewRouter(nil, nil, RouterConfig{})
	edit := NewEditorRouter(EditorRouterConfig{})
	port, _ := core.SpecByKey("HTTP_PORT")
	d := apiDocs{t: t, spec: &openapi3.T{
		OpenAPI: "3.0.3",
		Info:    &openapi3.Info{Title: "MoeTcha API", Version: "1.0.0", Description: "验证码服务与素材编辑器分别监听不同的端口。设置 `API_TOKENS` 后，网格合成和指标查询需要鉴权。设置 `EDITOR_TOKEN` 后，编辑器的所有接口都要验证令牌。\n\n客户端可用 `X-Request-ID` 指定请求标识。响应头中的值与 JSON 的 `request_id` 一致。"},
		Servers: openapi3.Servers{{URL: "http://localhost:" + port.Default, Description: serveTag}},
		Paths:   openapi3.NewPaths(),
		Components: &openapi3.Components{Schemas: openapi3.Schemas{}, SecuritySchemes: openapi3.SecuritySchemes{
			"Bearer":       {Value: &openapi3.SecurityScheme{Type: "http", Scheme: "bearer", Description: "`API_TOKENS` 中的任一令牌"}},
			"APIToken":     {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-API-Token"}},
			"EditorToken":  {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "header", Name: "X-Editor-Token"}},
			"EditorCookie": {Value: &openapi3.SecurityScheme{Type: "apiKey", In: "cookie", Name: editorTokenCookie}},
		}},
	}}
	d.addRoutes(serveTag, serve.Engine.Routes(), serveEndpoints(serve, d.challengeQuery()))
	d.addRoutes(editorTag, edit.Engine.Routes(), editorEndpoints(edit))
	d.spec.Components.Schemas["Failure"] = d.envelope(nil)

	raw, err := json.MarshalIndent(d.spec, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	// 从实际交付的 JSON 重新解析所有引用，并校验示例与模型是否一致。
	spec, err := openapi3.NewLoader().LoadFromData(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Validate(t.Context()); err != nil {
		t.Fatal(err)
	}
	d.spec = spec
	md := d.markdown()
	for path, want := range map[string][]byte{"../../API.md": md, "../../docs/openapi.json": append(raw, '\n')} {
		if *updateAPI {
			if err := os.WriteFile(path, want, 0644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s，请执行 go generate ./transport/http", err)
			continue
		}
		if !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
			t.Errorf("%s 与路由或模型不一致，请执行 go generate ./transport/http", path)
		}
	}
}

func (d *apiDocs) addRoutes(tag string, routes gin.RoutesInfo, endpoints []endpoint) {
	byHandler := map[string]gin.RoutesInfo{}
	for _, route := range routes {
		byHandler[route.Handler] = append(byHandler[route.Handler], route)
	}
	for _, e := range endpoints {
		name := runtime.FuncForPC(reflect.ValueOf(e.handler).Pointer()).Name()
		matches := byHandler[name]
		if len(matches) == 0 || e.summary == "" || e.description == "" || e.data == nil {
			d.t.Fatalf("%s 的文档重复、不完整或没有对应路由", name)
		}
		delete(byHandler, name)
		paths := map[string][]string{}
		for _, route := range matches {
			paths[route.Path] = append(paths[route.Path], route.Method)
		}
		for _, path := range slices.Sorted(maps.Keys(paths)) {
			d.addPath(tag, path, paths[path], e)
		}
	}
	for _, missing := range byHandler {
		for _, route := range missing {
			d.t.Errorf("%s 缺少接口说明 %s %s (%s)", tag, route.Method, route.Path, route.Handler)
		}
	}
	if d.t.Failed() {
		d.t.FailNow()
	}
}

func (d *apiDocs) addPath(tag, path string, methods []string, e endpoint) {
	parts := strings.Split(path, "/")
	var params []*openapi3.Parameter
	for i, part := range parts {
		if strings.HasPrefix(part, ":") || strings.HasPrefix(part, "*") {
			name := part[1:]
			parts[i] = "{" + name + "}"
			p := openapi3.NewPathParameter(name).WithSchema(openapi3.NewStringSchema())
			p.Description = map[string]string{"id": "素材包 ID", "key": "出题或合成时返回的 `asset_key`"}[name]
			params = append(params, p)
		}
	}
	path = strings.Join(parts, "/")
	item := d.spec.Paths.Value(path)
	if item == nil {
		item = &openapi3.PathItem{}
		d.spec.Paths.Set(path, item)
	}
	if tag == editorTag {
		host, _ := core.SpecByKey("EDITOR_HOST")
		port, _ := core.SpecByKey("EDITOR_PORT")
		item.Servers = openapi3.Servers{{URL: "http://" + host.Default + ":" + port.Default, Description: tag}}
	}
	for _, method := range methods {
		op := &openapi3.Operation{Tags: []string{tag}, Summary: e.summary, Description: e.description}
		if len(e.curl) > 0 {
			servers := d.spec.Servers
			if len(item.Servers) > 0 {
				servers = item.Servers
			}
			url := servers[0].URL + strings.ReplaceAll(path, "{key}", "a1b2c3d4")
			op.Description += "\n\n```bash\n" + strings.ReplaceAll(strings.Join(e.curl, "\n"), "$URL", url) + "\n```"
		}
		op.OperationID = strings.ToLower(method) + strings.NewReplacer("/", "_", "{", "", "}", "").Replace(path)
		for _, p := range append(params, e.query...) {
			op.AddParameter(p)
		}
		switch {
		case tag == editorTag:
			op.Security = &openapi3.SecurityRequirements{{"EditorToken": {}}, {"EditorCookie": {}}, {}}
		case e.apiToken:
			op.Security = &openapi3.SecurityRequirements{{"Bearer": {}}, {"APIToken": {}}, {}}
		}
		if e.body != nil {
			body := openapi3.NewRequestBody().WithRequired(true)
			if _, ok := e.body.(uploadBody); ok {
				body.WithFormDataSchema(openapi3.NewObjectSchema().WithProperty("file", openapi3.NewStringSchema().WithFormat("binary")).WithRequired([]string{"file"}))
			} else {
				body.WithJSONSchemaRef(d.schema(e.body))
				for id, example := range e.requestExamples {
					body.Content["application/json"].WithExample(id, example)
				}
			}
			op.RequestBody = &openapi3.RequestBodyRef{Value: body}
		}
		d.responses(op, method, e)
		if method == http.MethodConnect {
			item.Extensions = map[string]any{"x-connect": op}
		} else {
			if item.GetOperation(method) != nil {
				d.t.Fatalf("重复的接口 %s %s", method, path)
			}
			item.SetOperation(method, op)
		}
	}
	d.routes = append(d.routes, documentedRoute{path, methods})
}

func (d *apiDocs) responses(op *openapi3.Operation, method string, e endpoint) {
	status := http.StatusOK
	if e.created {
		status = http.StatusCreated
	}
	response := openapi3.NewResponse().WithDescription(e.summary)
	if method != http.MethodHead {
		if formats, image := e.data.(imageBody); image {
			response.WithContent(openapi3.NewContentWithSchema(openapi3.NewStringSchema().WithFormat("binary"), formats))
		} else {
			response.WithJSONSchemaRef(d.envelope(e.data))
			for id, data := range e.dataExamples {
				if health, ok := data.(healthResult); ok {
					health.Method = method
					data = health
					id = method
				}
				response.Content["application/json"].WithExample(id, apiResponse{OK: true, Data: data, RequestID: "a1b2c3d4", Timestamp: "2026-08-01T12:00:00Z"})
			}
		}
	}
	op.AddResponse(status, response)
	if method == http.MethodOptions {
		op.AddResponse(204, openapi3.NewResponse().WithDescription("CORS 预检，无响应体"))
	}
	codes := map[int][]string{}
	if op.Security != nil {
		codes[401] = []string{CodeUnauthorized}
	}
	for _, code := range e.errors {
		status := requestErrors[code].status
		if _, ok := verificationErrors[code]; ok {
			status = verifyErrorStatus(code)
		}
		if status == 0 {
			d.t.Fatalf("错误码 %s 缺少说明", code)
		}
		codes[status] = append(codes[status], code)
		if code == CodePreviewUnavailable {
			codes[404] = append(codes[404], code)
		}
	}
	for status, names := range codes {
		failure := openapi3.NewResponse().WithDescription(strings.Join(names, " / ")).WithJSONSchemaRef(openapi3.NewSchemaRef(schemaPrefix+"Failure", nil))
		if slices.Contains(names, CodeValidationFailed) {
			issue := editor.Issue{Scope: "grid_images[0]", Code: editor.IssueImageTagsEmpty, Message: "Grid 图片「a.webp」至少需要一个标签", Target: &editor.Target{Kind: "grid", File: "a.webp"}}
			failure.Content["application/json"].WithExample("Validation", apiResponse{
				Error:     &apiError{Code: CodeValidationFailed, Message: "素材包校验不通过", Details: []editor.Issue{issue}},
				RequestID: "a1b2c3d4", Timestamp: "2026-08-01T12:00:00Z",
			})
		}
		if status == 429 {
			failure.Headers = openapi3.Headers{"Retry-After": {Value: &openapi3.Header{Parameter: openapi3.Parameter{Description: "重试前建议等待的秒数", Schema: openapi3.NewIntegerSchema().NewRef()}}}}
		}
		op.AddResponse(status, failure)
	}
}

func (d *apiDocs) envelope(data any) *openapi3.SchemaRef {
	ref := d.schema(apiResponse{})
	s := ref.Value
	s.Required = []string{"ok", "request_id", "timestamp"}
	s.Properties["ok"].Value.WithEnum(data != nil)
	if data == nil {
		delete(s.Properties, "data")
		s.Required = append(s.Required, "error")
		d.spec.Components.Schemas["apiError"].Value.Properties["details"] = d.schema([]editor.Issue{})
	} else {
		delete(s.Properties, "error")
		s.Required = append(s.Required, "data")
		s.Properties["data"] = d.schema(data)
	}
	return ref
}

func (d *apiDocs) schema(value any) *openapi3.SchemaRef {
	schemas := d.spec.Components.Schemas
	if metrics, ok := value.(map[string]int64); ok {
		s := openapi3.NewObjectSchema()
		for name := range metrics {
			s.WithProperty(name, openapi3.NewInt64Schema())
		}
		s.Required = slices.Sorted(maps.Keys(metrics))
		s.WithProperty("active_sessions", openapi3.NewInt64Schema())
		schemas["Metrics"] = s.NewRef()
		return openapi3.NewSchemaRef(schemaPrefix+"Metrics", nil)
	}
	_, envelope := value.(apiResponse)
	_, query := value.(challengeRequest)
	opts := []openapi3gen.Option{
		openapi3gen.CreateComponentSchemas(openapi3gen.ExportComponentSchemasOptions{ExportComponentSchemas: true, ExportTopLevelSchema: !envelope && !query}),
		openapi3gen.SchemaCustomizer(customizeSchema),
	}
	if query {
		opts = append(opts, openapi3gen.UseAllExportedFields(), openapi3gen.CreateFieldNameGenerator(func(f reflect.StructField, _ string) string { return f.Tag.Get("form") }))
	}
	ref, err := openapi3gen.NewSchemaRefForValue(value, schemas, opts...)
	if err != nil {
		d.t.Fatalf("生成 %T 模型失败 %v", value, err)
	}
	return ref
}

func customizeSchema(name string, typ reflect.Type, tag reflect.StructTag, s *openapi3.Schema) error {
	s.Description = tag.Get("doc")
	if enum := tag.Get("enum"); enum != "" {
		for _, v := range strings.Split(enum, ",") {
			s.Enum = append(s.Enum, v)
		}
	}
	if name == "expires_at" || name == "timestamp" {
		s.Format = "date-time"
	}
	if typ.Kind() != reflect.Struct {
		return nil
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		key, flags, _ := strings.Cut(f.Tag.Get("json"), ",")
		if s.Properties[key] == nil {
			continue
		}
		if f.Tag.Get("required") == "true" || (!strings.HasSuffix(typ.Name(), "Request") && !strings.Contains(flags, "omitempty")) {
			s.Required = append(s.Required, key)
		}
	}
	switch typ {
	case reflect.TypeFor[editor.Meta]():
		s.Required = []string{"pack_name"}
	case reflect.TypeFor[verifyRequest]():
		s.AnyOf = openapi3.SchemaRefs{
			openapi3.NewObjectSchema().WithRequired([]string{"grid"}).NewRef(),
			openapi3.NewObjectSchema().WithRequired([]string{"click"}).NewRef(),
		}
	case reflect.TypeFor[core.ChallengeResponse](), reflect.TypeFor[editor.PreviewResult]():
		s.Properties["type"].Value.WithEnum("grid", "click")
	case reflect.TypeFor[cropStateResult]():
		s.Properties["rect"] = &openapi3.SchemaRef{Value: &openapi3.Schema{AnyOf: openapi3.SchemaRefs{s.Properties["rect"], openapi3.NewObjectSchema().WithNullable().WithEnum(nil).NewRef()}}}
	case reflect.TypeFor[core.VerifyResult]():
		for _, code := range slices.Sorted(maps.Keys(unsolvedReasons)) {
			s.Properties["code"].Value.Enum = append(s.Properties["code"].Value.Enum, code)
		}
	}
	return nil
}

func (d *apiDocs) challengeQuery() []*openapi3.Parameter {
	fields := d.schema(challengeRequest{}).Value.Properties
	var params []*openapi3.Parameter
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		s := fields[name].Value
		params = append(params, openapi3.NewQueryParameter(name).WithDescription(s.Description).WithSchema(s))
	}
	return params
}
