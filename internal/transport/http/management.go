package http

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
)

func (s *SecurityHandlers) mountManagement(r chi.Router) {
	s.mountManagementCatalogRoutes(r)
	s.mountManagementQueryRoutes(r)
	s.mountManagementCommandRoutes(r)
	if s.Applications != nil {
		s.mountApplicationRoutes(r)
	}
}

func (s *SecurityHandlers) mountManagementCatalogRoutes(r chi.Router) {
	m := s.Management
	// @Summary 删除成员
	// @Tags 成员管理
	// @Description 逻辑删除成员、撤销其所有 Key 并解除分组关联；保留历史用量和操作日志。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "成员 ID"
	// @Success 200 {object} response
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/members/{id} [delete]
	r.Delete("/members/{id}", deleteEndpoint(m.DeleteMember))
	// @Summary 删除分组
	// @Tags 分组与授权
	// @Description 逻辑删除分组，并解除其用户关系和模型授权；保留操作日志。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "分组 ID"
	// @Success 200 {object} response
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/groups/{id} [delete]
	r.Delete("/groups/{id}", deleteEndpoint(m.DeleteGroup))
	// @Summary 创建官方模型
	// @Tags 模型与资源
	// @Description 官方名称、编码及非空输入输出类型必填；新模型默认停用，接入映射单独配置。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param body body ModelRequest true "模型字段"
	// @Success 201 {object} response{data=mgmt.Model}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/models [post]
	r.Post("/models", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[ModelRequest](w, req)
		if !ok {
			return
		}
		data, err := m.CreateModel(req.Context(), adminFrom(req), input.modelInput(), requestMeta(req))
		adminResult(w, req, 201, data, err)
	})
	// @Summary 编辑官方模型
	// @Tags 模型与资源
	// @Description 替换模型元数据，保留启停状态和 ID 关联；修改编码会改变客户端调用标识。被知识库使用的向量模型不能修改编码、类型和向量规格，否则返回 409 EMBEDDING_MODEL_IN_USE。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "模型 ID"
	// @Param body body ModelRequest true "完整模型字段"
	// @Success 200 {object} response{data=mgmt.Model}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/models/{id} [put]
	r.Put("/models/{id}", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[ModelRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.UpdateModel(req.Context(), adminFrom(req), id, input.modelInput(), requestMeta(req))
		adminResult(w, req, 200, data, err)
	})
	// @Summary 删除官方模型
	// @Tags 模型与资源
	// @Description 逻辑删除模型，并解除其服务商映射和分组授权；保留历史用量和操作日志。被知识库使用的向量模型返回 409 EMBEDDING_MODEL_IN_USE。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "模型 ID"
	// @Success 200 {object} response
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/models/{id} [delete]
	r.Delete("/models/{id}", deleteEndpoint(m.DeleteModel))
	// @Summary 查看模型的服务商优先级
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "模型 ID"
	// @Success 200 {object} response{data=[]mgmt.ModelProviderMapping}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/models/{id}/provider-priorities [get]
	r.Get("/models/{id}/provider-priorities", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.ModelProviderMappings(req.Context(), adminFrom(req), id)
		adminResult(w, req, 200, data, err)
	})
	// @Summary 批量更新模型的服务商优先级
	// @Tags 模型与资源
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "模型 ID"
	// @Param body body ModelProviderPriorityRequest true "完整映射快照与优先级"
	// @Success 200 {object} response{data=[]mgmt.ModelProviderMapping}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/models/{id}/provider-priorities [put]
	r.Put("/models/{id}/provider-priorities", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[ModelProviderPriorityRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.UpdateModelProviderPriorities(req.Context(), adminFrom(req), id, input.inputs(), requestMeta(req))
		adminResult(w, req, 200, data, err)
	})
	// @Summary 创建服务商
	// @Tags 模型与资源
	// @Description 新服务商默认停用；至少配置一种 HTTPS 兼容协议地址，模型映射可稍后配置。启用服务商时必须至少存在一条模型映射和一个可用凭据。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param body body ProviderRequest true "服务商字段"
	// @Success 201 {object} response{data=mgmt.Provider}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers [post]
	r.Post("/providers", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[ProviderRequest](w, req)
		if !ok {
			return
		}
		data, err := m.CreateProvider(req.Context(), adminFrom(req), input.providerInput(), requestMeta(req))
		adminResult(w, req, 201, data, err)
	})
	// @Summary 测试服务商代理
	// @Tags 模型与资源
	// @Description 使用尚未保存的代理配置访问服务商接口地址，不携带服务商凭据，也不保存任何配置。代理地址中的用户名或密码为 ****** 时沿用该服务商已保存的值，Header 值留空时同样沿用。HTTP 200 后仍需检查 data.ok 和 data.code；data.ok 为 true 只表示经代理收到了服务商响应，data.httpStatus 可能是 401、404 等状态码。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param body body ProviderProxyTestRequest true "代理与服务商地址"
	// @Success 200 {object} response{data=mgmt.ProxyTestResult}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/test-proxy [post]
	r.Post("/providers/test-proxy", func(w http.ResponseWriter, req *http.Request) {
		request, ok := decodeRequest[ProviderProxyTestRequest](w, req)
		if !ok {
			return
		}
		input, _ := request.input()
		data, err := m.TestProviderProxy(req.Context(), adminFrom(req), input)
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 获取可初始化的官方服务商
	// @Tags 模型与资源
	// @Description 返回应用内置的官方服务商选项，不访问外部网络。
	// @Produce json
	// @Security AdminBearer
	// @Param locale query string true "界面语言" Enums(zh-CN,en-US)
	// @Success 200 {object} response{data=[]mgmt.ProviderInitializeOption}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/initialize-options [get]
	r.Get("/providers/initialize-options", func(w http.ResponseWriter, req *http.Request) {
		locale, err := optionalQueryValue(req, "locale")
		if err == nil && len(req.URL.Query()) != 1 {
			err = appsec.ErrInvalidArgument
		}
		var data []mgmt.ProviderInitializeOption
		if err == nil {
			data, err = m.OfficialProviderInitializationOptions(locale)
		}
		adminResult(w, req, 200, data, err)
	})
	// @Summary 初始化官方服务商
	// @Tags 模型与资源
	// @Description 幂等补齐用户选定的内置官方服务商和协议地址，并按界面语言同步其内置名称及官方网站；其他已有配置保持不变，也不会访问外部网络。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param body body ProviderInitializeRequest true "界面语言与厂商编码"
	// @Failure 400 {object} response
	// @Success 200 {object} response{data=mgmt.ProviderInitializeResult}
	// @Failure 401 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/initialize [post]
	r.Post("/providers/initialize", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[ProviderInitializeRequest](w, req)
		if !ok {
			return
		}
		data, err := m.InitializeOfficialProviders(req.Context(), adminFrom(req), input.providerInitializeInput(), requestMeta(req))
		adminResult(w, req, 200, data, err)
	})
	// @Summary 编辑服务商
	// @Tags 模型与资源
	// @Description 替换服务商接入信息和模型映射；移除的映射将停用并逻辑删除。代理地址中的用户名或密码为 ****** 时沿用已保存的值，不含用户名和密码表示代理无需认证；代理 Header 值留空时沿用已保存的值。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "服务商 ID"
	// @Param body body ProviderRequest true "服务商字段"
	// @Success 200 {object} response{data=mgmt.Provider}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/{id} [put]
	r.Put("/providers/{id}", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[ProviderRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.UpdateProvider(req.Context(), adminFrom(req), id, input.providerInput(), requestMeta(req))
		adminResult(w, req, 200, data, err)
	})
	// @Summary 删除服务商
	// @Tags 模型与资源
	// @Description 逻辑删除服务商，并停用其模型映射和服务商密钥；历史用量和操作日志保留。映射了被知识库使用的向量模型时返回 409 EMBEDDING_MODEL_IN_USE。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "服务商 ID"
	// @Success 200 {object} response
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/{id} [delete]
	r.Delete("/providers/{id}", deleteEndpoint(m.DeleteProvider))
	// @Summary 模型详情
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "模型 ID"
	// @Success 200 {object} response{data=mgmt.Model}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/models/{id} [get]
	r.Get("/models/{id}", detailEndpoint(m.Model))
}

func (s *SecurityHandlers) mountManagementQueryRoutes(r chi.Router) {
	m := s.Management
	// @Summary 成员列表
	// @Tags 成员管理
	// @Description 按 ID 倒序分页，最新成员在前；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。
	// @Produce json
	// @Security AdminBearer
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Success 200 {object} response{data=PageResponse[mgmt.Member]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/members [get]
	r.Get("/members", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Member], error) {
		return m.Members(req.Context(), adminFrom(req), p)
	}, func(v mgmt.Member) int64 { return v.ID }))
	// @Summary 搜索成员候选项
	// @Tags 成员管理
	// @Description 按用户名模糊匹配当前部署实例中的成员，供实时自动完成使用。
	// @Produce json
	// @Security AdminBearer
	// @Param name query string true "用户名关键字"
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Success 200 {object} response{data=PageResponse[mgmt.Member]}
	// @Failure 400,401,503 {object} response
	// @Router /api/v1/members/suggestions [get]
	r.Get("/members/suggestions", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Member], error) {
		name, err := optionalQueryValue(req, "name")
		if err != nil {
			return mgmt.PageData[mgmt.Member]{}, err
		}
		return m.MemberSuggestions(req.Context(), adminFrom(req), p, name)
	}, func(v mgmt.Member) int64 { return v.ID }, "name"))
	// @Summary 分组列表
	// @Tags 分组与授权
	// @Description 按 ID 倒序分页，最新分组在前；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。
	// @Produce json
	// @Security AdminBearer
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Param status query string false "分组状态" Enums(ACTIVE,DISABLED)
	// @Success 200 {object} response{data=PageResponse[mgmt.Group]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/groups [get]
	r.Get("/groups", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Group], error) {
		status, err := optionalQueryValue(req, "status")
		if err != nil {
			return mgmt.PageData[mgmt.Group]{}, err
		}
		return m.GroupsByStatus(req.Context(), adminFrom(req), p, status)
	}, func(v mgmt.Group) int64 { return v.ID }, "status"))
	// @Summary 逻辑模型列表
	// @Tags 模型与资源
	// @Description 按 ID 倒序分页，最新模型在前；可通过 status 只查询启用或停用模型；将 nextCursor 作为下一次请求的 after。
	// @Produce json
	// @Security AdminBearer
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Param status query string false "模型状态" Enums(ACTIVE,DISABLED)
	// @Success 200 {object} response{data=PageResponse[mgmt.Model]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/models [get]
	r.Get("/models", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Model], error) {
		status, err := optionalQueryValue(req, "status")
		if err != nil {
			return mgmt.PageData[mgmt.Model]{}, err
		}
		return m.Models(req.Context(), adminFrom(req), p, status)
	}, func(v mgmt.Model) int64 { return v.ID }, "status"))
	// @Summary 供应商列表
	// @Tags 模型与资源
	// @Description 按 ID 倒序分页，最新供应商在前；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。
	// @Produce json
	// @Security AdminBearer
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Param type query string false "供应商类型" Enums(OFFICIAL,PLATFORM,PARTNER,CUSTOM)
	// @Success 200 {object} response{data=PageResponse[mgmt.Provider]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/providers [get]
	r.Get("/providers", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Provider], error) {
		providerType, err := optionalQueryValue(req, "type")
		if err != nil {
			return mgmt.PageData[mgmt.Provider]{}, err
		}
		return m.Providers(req.Context(), adminFrom(req), p, providerType)
	}, func(v mgmt.Provider) int64 { return v.ID }, "type"))
	// @Summary 资源列表
	// @Tags 模型与资源
	// @Description 按 ID 倒序分页，最新资源在前；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。
	// @Produce json
	// @Security AdminBearer
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Success 200 {object} response{data=PageResponse[mgmt.Resource]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/resources [get]
	r.Get("/resources", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Resource], error) {
		return m.Resources(req.Context(), adminFrom(req), p)
	}, func(v mgmt.Resource) int64 { return v.ID }))
	// @Summary 操作日志
	// @Tags 操作日志
	// @Description 按 ID 倒序分页，最新操作在前；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。过滤条件同时作用于列表和 total，翻页时须保持不变。
	// @Produce json
	// @Security AdminBearer
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Param keyword query string false "关键字：去除首尾空白后最多 100 个字符；不区分大小写包含匹配操作人、操作类型、目标类型、目标名称、目标 ID、请求 ID 和结果" maxlength(100)
	// @Param type query string false "操作类型，精确匹配，例如 RESOURCE_PRICE_UPDATE；去除首尾空白后须匹配 ^[A-Z][A-Z0-9_]{0,47}$，否则返回 400"
	// @Param result query string false "操作结果" Enums(SUCCESS,FAILED)
	// @Success 200 {object} response{data=PageResponse[mgmt.Operation]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/operation-logs [get]
	r.Get("/operation-logs", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Operation], error) {
		filter, err := operationLogFilter(req)
		if err != nil {
			return mgmt.PageData[mgmt.Operation]{}, err
		}
		return m.Operations(req.Context(), adminFrom(req), p, filter)
	}, func(v mgmt.Operation) int64 { return v.ID }, operationLogFilterQueryNames...))
	// @Summary 成员 Access Key 列表
	// @Tags 访问密钥
	// @Description 按 ID 倒序分页，最新签发的密钥在前；limit=1 获取最新一条，将 nextCursor 作为 after 查询更早的密钥。仅返回脱敏密钥，不返回完整密钥。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Param expiry query string false "all 或 unexpired（仅有效且未撤销），默认 all" Enums(all,unexpired)
	// @Success 200 {object} response{data=PageResponse[mgmt.Key]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/members/{id}/keys [get]
	r.Get("/members/{id}/keys", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Key], error) {
		id, err := routeID(req, "id")
		if err != nil {
			return mgmt.PageData[mgmt.Key]{}, err
		}
		expiry, err := optionalQueryValue(req, "expiry")
		if err != nil {
			return mgmt.PageData[mgmt.Key]{}, err
		}
		return m.Keys(req.Context(), adminFrom(req), id, p, expiry)
	}, func(v mgmt.Key) int64 { return v.ID }, "expiry"))
	// @Summary 用户所属分组列表
	// @Tags 成员管理
	// @Description 按分组 ID 倒序分页；用于查看和编辑用户的分组关系。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "用户 ID"
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Success 200 {object} response{data=PageResponse[mgmt.Group]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/members/{id}/groups [get]
	r.Get("/members/{id}/groups", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Group], error) {
		id, err := routeID(req, "id")
		if err != nil {
			return mgmt.PageData[mgmt.Group]{}, err
		}
		return m.MemberGroups(req.Context(), adminFrom(req), id, p)
	}, func(v mgmt.Group) int64 { return v.ID }))
	// @Summary 分组成员列表
	// @Tags 分组与授权
	// @Description 按成员 ID 倒序分页；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Success 200 {object} response{data=PageResponse[mgmt.Member]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/groups/{id}/members [get]
	r.Get("/groups/{id}/members", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Member], error) {
		id, err := routeID(req, "id")
		if err != nil {
			return mgmt.PageData[mgmt.Member]{}, err
		}
		return m.GroupMembers(req.Context(), adminFrom(req), id, p)
	}, func(v mgmt.Member) int64 { return v.ID }))
	// @Summary 分组授权模型列表
	// @Tags 分组与授权
	// @Description 按模型 ID 倒序分页；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Success 200 {object} response{data=PageResponse[mgmt.Model]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/groups/{id}/models [get]
	r.Get("/groups/{id}/models", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.Model], error) {
		id, err := routeID(req, "id")
		if err != nil {
			return mgmt.PageData[mgmt.Model]{}, err
		}
		return m.GroupModels(req.Context(), adminFrom(req), id, p)
	}, func(v mgmt.Model) int64 { return v.ID }))
	// @Summary 分组可检索的知识库列表
	// @Tags 分组与授权
	// @Description 按知识库 ID 倒序分页；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。包含已停用的知识库，status 为 DISABLED 的知识库暂不能检索。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Success 200 {object} response{data=PageResponse[mgmt.KnowledgeBaseSummary]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/groups/{id}/knowledge-bases [get]
	r.Get("/groups/{id}/knowledge-bases", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.KnowledgeBaseSummary], error) {
		id, err := routeID(req, "id")
		if err != nil {
			return mgmt.PageData[mgmt.KnowledgeBaseSummary]{}, err
		}
		return m.GroupKnowledgeBases(req.Context(), adminFrom(req), id, p)
	}, func(v mgmt.KnowledgeBaseSummary) int64 { return v.ID }))
	// @Summary 分组可路由的服务商列表
	// @Tags 分组与授权
	// @Description 按服务商 ID 倒序分页；将 nextCursor 作为下一次请求的 after，继续查询更小的 ID。同一个模型映射到多个服务商时，网关只在分组已授权的服务商里选路和故障转移。包含已停用的服务商，status 为 DISABLED 的服务商不参与路由。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param after query string false "上一页 nextCursor，默认从头查询"
	// @Param limit query int false "每页数量" minimum(1) maximum(100) default(50)
	// @Success 200 {object} response{data=PageResponse[mgmt.ProviderSummary]}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/groups/{id}/providers [get]
	r.Get("/groups/{id}/providers", listEndpoint(func(req *http.Request, p mgmt.Page) (mgmt.PageData[mgmt.ProviderSummary], error) {
		id, err := routeID(req, "id")
		if err != nil {
			return mgmt.PageData[mgmt.ProviderSummary]{}, err
		}
		return m.GroupProviders(req.Context(), adminFrom(req), id, p)
	}, func(v mgmt.ProviderSummary) int64 { return v.ID }))
	// @Summary 成员详情
	// @Tags 成员管理
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=mgmt.Member}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/members/{id} [get]
	r.Get("/members/{id}", detailEndpoint(m.Member))
	// @Summary 分组详情
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=mgmt.Group}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/groups/{id} [get]
	r.Get("/groups/{id}", detailEndpoint(m.Group))
	// @Summary 资源详情
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=mgmt.Resource}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Router /api/v1/resources/{id} [get]
	r.Get("/resources/{id}", detailEndpoint(m.Resource))
	// @Summary 凭证价格配置与历史版本
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "凭证 ID（正整数字符串）"
	// @Success 200 {object} response{data=mgmt.CredentialPrices}
	// @Router /api/v1/resources/{id}/prices [get]
	r.Get("/resources/{id}/prices", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.CredentialPrices(req.Context(), adminFrom(req), id)
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 录入或修改按量凭证模型单价
	// @Tags 模型与资源
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "凭证 ID（正整数字符串）"
	// @Param modelId path string true "供应方模型映射 ID（正整数字符串）"
	// @Param body body SaveModelPriceRequest true "每百万 Token 的单价"
	// @Success 200 {object} response{data=mgmt.ModelPrice}
	// @Router /api/v1/resources/{id}/prices/models/{modelId} [put]
	r.Put("/resources/{id}/prices/models/{modelId}", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		modelID, err := routeID(req, "modelId")
		if err != nil {
			securityError(w, req, err)
			return
		}
		input, ok := decodeRequest[SaveModelPriceRequest](w, req)
		if !ok {
			return
		}
		data, err := m.SaveModelPrice(req.Context(), adminFrom(req), id, mgmt.ModelPriceInput{
			ProviderModelID: modelID, Currency: input.Currency, InputPrice: input.InputPrice,
			OutputPrice: input.OutputPrice, CachedInputPrice: input.CachedInputPrice,
			CacheCreationInputPrice: input.CacheCreationInputPrice, EffectiveAt: input.EffectiveAt,
		}, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 修改模型价格版本
	// @Tags 模型与资源
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "凭证 ID"
	// @Param modelId path string true "供应方模型映射 ID"
	// @Param priceId path string true "价格版本 ID"
	// @Param body body SaveModelPriceRequest true "价格版本"
	// @Success 200 {object} response{data=mgmt.ModelPrice}
	// @Router /api/v1/resources/{id}/prices/models/{modelId}/{priceId} [put]
	r.Put("/resources/{id}/prices/models/{modelId}/{priceId}", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		modelID, err := routeID(req, "modelId")
		if err != nil {
			securityError(w, req, err)
			return
		}
		priceID, err := routeID(req, "priceId")
		if err != nil {
			securityError(w, req, err)
			return
		}
		input, ok := decodeRequest[SaveModelPriceRequest](w, req)
		if !ok {
			return
		}
		data, err := m.UpdateModelPrice(req.Context(), adminFrom(req), id, priceID, mgmt.ModelPriceInput{
			ProviderModelID: modelID, Currency: input.Currency, InputPrice: input.InputPrice,
			OutputPrice: input.OutputPrice, CachedInputPrice: input.CachedInputPrice,
			CacheCreationInputPrice: input.CacheCreationInputPrice, EffectiveAt: input.EffectiveAt,
		}, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 删除模型价格版本
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "凭证 ID"
	// @Param modelId path string true "供应方模型映射 ID"
	// @Param priceId path string true "价格版本 ID"
	// @Success 200 {object} response
	// @Router /api/v1/resources/{id}/prices/models/{modelId}/{priceId} [delete]
	r.Delete("/resources/{id}/prices/models/{modelId}/{priceId}", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		modelID, err := routeID(req, "modelId")
		if err != nil {
			securityError(w, req, err)
			return
		}
		priceID, err := routeID(req, "priceId")
		if err != nil {
			securityError(w, req, err)
			return
		}
		err = m.DeleteModelPrice(req.Context(), adminFrom(req), id, modelID, priceID, requestMeta(req))
		adminResult(w, req, http.StatusOK, map[string]bool{"deleted": true}, err)
	})
	// @Summary 录入或修改订阅凭证周期费用
	// @Tags 模型与资源
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "凭证 ID（正整数字符串）"
	// @Param body body SaveSubscriptionPriceRequest true "订阅周期费用"
	// @Success 200 {object} response{data=mgmt.SubscriptionPrice}
	// @Router /api/v1/resources/{id}/prices/subscription [put]
	r.Put("/resources/{id}/prices/subscription", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		input, ok := decodeRequest[SaveSubscriptionPriceRequest](w, req)
		if !ok {
			return
		}
		data, err := m.SaveSubscriptionPrice(req.Context(), adminFrom(req), id, mgmt.SubscriptionPriceInput{
			Currency: input.Currency, PeriodAmount: input.PeriodAmount,
			BillingPeriod: input.BillingPeriod, EffectiveAt: input.EffectiveAt,
		}, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 修改订阅费用版本
	// @Tags 模型与资源
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "凭证 ID"
	// @Param priceId path string true "价格版本 ID"
	// @Param body body SaveSubscriptionPriceRequest true "订阅费用版本"
	// @Success 200 {object} response{data=mgmt.SubscriptionPrice}
	// @Router /api/v1/resources/{id}/prices/subscription/{priceId} [put]
	r.Put("/resources/{id}/prices/subscription/{priceId}", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		priceID, err := routeID(req, "priceId")
		if err != nil {
			securityError(w, req, err)
			return
		}
		input, ok := decodeRequest[SaveSubscriptionPriceRequest](w, req)
		if !ok {
			return
		}
		data, err := m.UpdateSubscriptionPrice(req.Context(), adminFrom(req), id, priceID, mgmt.SubscriptionPriceInput{
			Currency: input.Currency, PeriodAmount: input.PeriodAmount,
			BillingPeriod: input.BillingPeriod, EffectiveAt: input.EffectiveAt,
		}, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 删除订阅费用版本
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "凭证 ID"
	// @Param priceId path string true "价格版本 ID"
	// @Success 200 {object} response
	// @Router /api/v1/resources/{id}/prices/subscription/{priceId} [delete]
	r.Delete("/resources/{id}/prices/subscription/{priceId}", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		priceID, err := routeID(req, "priceId")
		if err != nil {
			securityError(w, req, err)
			return
		}
		err = m.DeleteSubscriptionPrice(req.Context(), adminFrom(req), id, priceID, requestMeta(req))
		adminResult(w, req, http.StatusOK, map[string]bool{"deleted": true}, err)
	})
	// @Summary 资源订阅额度
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=[]mgmt.ResourceQuota}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/resources/{id}/quotas [get]
	r.Get("/resources/{id}/quotas", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.ResourceQuotas(req.Context(), adminFrom(req), id)
		adminResult(w, req, 200, data, err)
	})
	// @Summary 刷新订阅额度
	// @Tags 模型与资源
	// @Description 仅支持订阅资源。Codex 等订阅由认证适配器只读查询额度，并返回可用重置卡；Claude 订阅优先使用 Haiku 系列模型映射发送一次输出 1 个 Token 的最小推理请求，只从响应头读取 5 小时、7 天统一限额并保存。会消耗极少量订阅额度，可能开启新的 5 小时窗口；不改变凭据运行状态。HTTP 200 后仍需检查 data.ok 和 data.code。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=mgmt.QuotaRefreshResult}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/resources/{id}/refresh-quota [post]
	r.Post("/resources/{id}/refresh-quota", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.RefreshResourceQuota(req.Context(), adminFrom(req), id, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 使用 ChatGPT 额度重置卡
	// @Tags 模型与资源
	// @Description 仅支持 OpenAI 个人订阅；调用 Codex 官方 App Server 消耗一张额度重置卡，并立即刷新额度状态。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param body body ConsumeResetCreditRequest true "幂等键与可选重置卡 ID"
	// @Success 200 {object} response{data=mgmt.ResetCreditConsumeResult}
	// @Failure 400,401,404,409,422,503 {object} response
	// @Router /api/v1/resources/{id}/rate-limit-reset-credit/consume [post]
	r.Post("/resources/{id}/rate-limit-reset-credit/consume", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		input, ok := decodeRequest[ConsumeResetCreditRequest](w, req)
		if !ok {
			return
		}
		data, err := m.ConsumeResourceResetCredit(
			req.Context(), adminFrom(req), id, input.IdempotencyKey, input.CreditID, requestMeta(req),
		)
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 同步服务商官方模型目录
	// @Tags 模型与资源
	// @Description 使用已配置的 API Key 从官方接口同步。当前支持 OpenAI、Google、DeepSeek、智谱 AI、月之暗面和通义千问。创建的模型默认启用并自动建立服务商映射，其他既有配置保持不变。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "服务商 ID（正整数字符串）"
	// @Success 200 {object} response{data=mgmt.ModelSyncResult}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/{id}/sync-models [post]
	r.Post("/providers/{id}/sync-models", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.SyncProviderModels(req.Context(), adminFrom(req), id, requestMeta(req))
		adminResult(w, req, 200, data, err)
	})
	// @Summary 服务商详情
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "服务商 ID"
	// @Success 200 {object} response{data=mgmt.ProviderDetail}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/{id} [get]
	r.Get("/providers/{id}", detailEndpoint(m.Provider))

}

func (s *SecurityHandlers) mountManagementCommandRoutes(r chi.Router) {
	m := s.Management
	// @Summary 创建成员
	// @Tags 成员管理
	// @Produce json
	// @Security AdminBearer
	// @Accept json
	// @Param body body CreateMemberRequest true "请求参数"
	// @Success 201 {object} response{data=mgmt.Member}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/members [post]
	r.Post("/members", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[CreateMemberRequest](w, req)
		if !ok {
			return
		}
		groupIDs, err := requestIDs(input.GroupIDs)
		if err != nil {
			securityError(w, req, appsec.ErrInvalidArgument)
			return
		}
		data, err := m.CreateMemberWithGroups(req.Context(), adminFrom(req), input.Name, input.Remark, groupIDs, requestMeta(req))
		adminResult(w, req, 201, data, err)
	})
	// @Summary 编辑用户
	// @Tags 成员管理
	// @Description 更新用户名称、备注和所属分组，所有变更在同一事务内生效。
	// @Produce json
	// @Security AdminBearer
	// @Accept json
	// @Param id path string true "用户 ID"
	// @Param body body UpdateMemberRequest true "请求参数"
	// @Success 200 {object} response{data=mgmt.Member}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/members/{id} [put]
	r.Put("/members/{id}", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[UpdateMemberRequest](w, req)
		if !ok {
			return
		}
		groupIDs, err := requestIDs(input.GroupIDs)
		if err != nil {
			securityError(w, req, appsec.ErrInvalidArgument)
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.UpdateMemberWithGroups(req.Context(), adminFrom(req), id, input.Name, input.Remark, groupIDs, requestMeta(req))
		adminResult(w, req, 200, data, err)
	})
	// @Summary 增加用户月度 Token 配额
	// @Tags 成员管理
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "用户 ID"
	// @Param body body AddTokenQuotaRequest true "增加额度和可选原因"
	// @Success 200 {object} response{data=mgmt.Member}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/members/{id}/token-quota/add [post]
	r.Post("/members/{id}/token-quota/add", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[AddTokenQuotaRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.AddMemberTokenQuota(req.Context(), adminFrom(req), id, input.TokenAmount(), input.Reason, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 取消用户月度 Token 配额限制
	// @Tags 成员管理
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "用户 ID"
	// @Success 200 {object} response{data=mgmt.Member}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/members/{id}/token-quota [delete]
	r.Delete("/members/{id}/token-quota", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.RemoveMemberTokenQuota(req.Context(), adminFrom(req), id, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 创建分组
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Accept json
	// @Param body body CreateGroupRequest true "请求参数"
	// @Success 201 {object} response{data=mgmt.Group}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/groups [post]
	r.Post("/groups", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[CreateGroupRequest](w, req)
		if !ok {
			return
		}
		modelIDs, err := requestIDs(input.ModelIDs)
		if err != nil {
			securityError(w, req, appsec.ErrInvalidArgument)
			return
		}
		knowledgeBaseIDs, err := optionalRequestIDs(input.KnowledgeBaseIDs)
		if err != nil {
			securityError(w, req, appsec.ErrInvalidArgument)
			return
		}
		providerIDs, err := optionalRequestIDs(input.ProviderIDs)
		if err != nil {
			securityError(w, req, appsec.ErrInvalidArgument)
			return
		}
		data, err := m.CreateGroupWithModels(req.Context(), adminFrom(req), input.Code, input.Name, input.Remark, modelIDs, knowledgeBaseIDs, providerIDs, requestMeta(req))
		adminResult(w, req, 201, data, err)
	})
	// @Summary 编辑分组
	// @Tags 分组与授权
	// @Description 更新分组名称、备注、允许访问的模型、可检索的知识库和可路由的服务商，所有变更在同一事务内生效。knowledgeBaseIds、providerIds 不传时保留现有授权，传数组时同步为该集合；新授予要求分组启用且知识库、服务商未停用。
	// @Produce json
	// @Security AdminBearer
	// @Accept json
	// @Param id path string true "分组 ID"
	// @Param body body UpdateGroupRequest true "请求参数"
	// @Success 200 {object} response{data=mgmt.Group}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/groups/{id} [put]
	r.Put("/groups/{id}", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[UpdateGroupRequest](w, req)
		if !ok {
			return
		}
		modelIDs, err := requestIDs(input.ModelIDs)
		if err != nil {
			securityError(w, req, appsec.ErrInvalidArgument)
			return
		}
		knowledgeBaseIDs, err := optionalRequestIDs(input.KnowledgeBaseIDs)
		if err != nil {
			securityError(w, req, appsec.ErrInvalidArgument)
			return
		}
		providerIDs, err := optionalRequestIDs(input.ProviderIDs)
		if err != nil {
			securityError(w, req, appsec.ErrInvalidArgument)
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.UpdateGroupWithModels(req.Context(), adminFrom(req), id, input.Name, input.Remark, modelIDs, knowledgeBaseIDs, providerIDs, requestMeta(req))
		adminResult(w, req, 200, data, err)
	})
	// @Summary 增加分组月度 Token 配额
	// @Tags 分组与授权
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "分组 ID"
	// @Param body body AddTokenQuotaRequest true "增加额度和可选原因"
	// @Success 200 {object} response{data=mgmt.Group}
	// @Failure 400,401,404,503 {object} response
	// @Router /api/v1/groups/{id}/token-quota/add [post]
	r.Post("/groups/{id}/token-quota/add", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[AddTokenQuotaRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.AddGroupTokenQuota(req.Context(), adminFrom(req), id, input.TokenAmount(), input.Reason, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 取消分组月度 Token 配额限制
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "分组 ID"
	// @Success 200 {object} response{data=mgmt.Group}
	// @Failure 400,401,404,409,503 {object} response
	// @Router /api/v1/groups/{id}/token-quota [delete]
	r.Delete("/groups/{id}/token-quota", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.RemoveGroupTokenQuota(req.Context(), adminFrom(req), id, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})
	// @Summary 创建资源
	// @Tags 模型与资源
	// @Description 创建 API Key 或个人订阅认证资源；凭证加密保存，订阅认证优先于 API Key 参与调用。
	// @Produce json
	// @Security AdminBearer
	// @Accept json
	// @Param body body CreateResourceRequest true "请求参数"
	// @Success 201 {object} response{data=mgmt.Resource}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/resources [post]
	r.Post("/resources", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[CreateResourceRequest](w, req)
		if !ok {
			return
		}
		priority := int32(100)
		if input.Priority != nil {
			priority = *input.Priority
		}
		data, err := m.CreateAuthenticationResource(req.Context(), adminFrom(req), mgmt.CreateResourceInput{
			ProviderID: input.ProviderID, Name: input.Name, Credential: input.Credential,
			AuthType: input.AuthType, AuthAdapter: input.AuthAdapter, Priority: priority,
			EffectiveAt: input.EffectiveAt, ExpiresAt: input.ExpiresAt,
		}, requestMeta(req))
		input.Credential = ""
		adminResult(w, req, 201, data, err)
	})
	// @Summary 删除资源
	// @Tags 模型与资源
	// @Description 删除上游认证凭据；删除后服务商没有剩余凭据时自动停用该服务商。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/resources/{id} [delete]
	r.Delete("/resources/{id}", deleteEndpoint(m.DeleteResource))
	// @Summary 启用或停用上游认证凭据
	// @Tags 模型与资源
	// @Description 控制单条订阅或 API Key 凭据是否参与后续请求选路；停用不影响订阅认证后台刷新，也不清除系统检测的故障状态。
	// @Accept json
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param body body UpdateResourceEnabledRequest true "目标启用状态"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/resources/{id}/enabled [patch]
	r.Patch("/resources/{id}/enabled", resourceEnabledEndpoint(m.SetResourceEnabled))
	// @Summary 更新资源凭证
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Accept json
	// @Param body body UpdateCredentialRequest true "请求参数"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/resources/{id}/credential [put]
	r.Put("/resources/{id}/credential", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[UpdateCredentialRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			input.Credential = ""
			securityError(w, req, err)
			return
		}
		err = m.UpdateCredential(req.Context(), adminFrom(req), id, input.Credential, requestMeta(req))
		input.Credential = ""
		adminResult(w, req, 200, UpdatedResponse{Updated: true}, err)
	})
	// @Summary 导出个人订阅认证文件
	// @Tags 模型与资源
	// @Description 仅支持导出 OpenAI OPENAI_CODEX 个人订阅凭据；响应为 auth.json 附件，并记录审计日志。
	// @Produce application/octet-stream
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Success 200 {file} binary
	// @Header 200 {string} Content-Disposition "attachment; filename=auth.json"
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/resources/{id}/credential/export [get]
	r.Get("/resources/{id}/credential/export", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		credential, err := m.ExportSubscriptionCredential(req.Context(), adminFrom(req), id, requestMeta(req))
		if err != nil {
			securityError(w, req, err)
			return
		}
		defer clear(credential)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="auth.json"`)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Length", strconv.Itoa(len(credential)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(credential)
	})
	// @Summary 测试资源连接
	// @Tags 模型与资源
	// @Description API Key 资源会使用指定协议发起最小模型推理，订阅资源会通过对应认证适配器读取额度（OpenAI 个人订阅使用 Codex 官方 App Server）；请求会产生外部网络调用。HTTP 200 后仍需检查 data.ok 和 data.code。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param protocol query string false "API Key 资源要测试的上游协议；未指定时优先 Anthropic" Enums(ANTHROPIC,OPENAI)
	// @Param providerModelMappingId query string false "API Key 资源要测试的服务商模型映射 ID；未指定时自动选择有效映射"
	// @Success 200 {object} response{data=mgmt.ConnectionResult}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/resources/{id}/test-connection [post]
	r.Post("/resources/{id}/test-connection", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		for name, values := range req.URL.Query() {
			if (name != "protocol" && name != "providerModelMappingId") || len(values) != 1 {
				securityError(w, req, appsec.ErrInvalidArgument)
				return
			}
		}
		protocol, err := optionalQueryValue(req, "protocol")
		if err != nil {
			securityError(w, req, err)
			return
		}
		providerModelMappingID := int64(0)
		mappingValue, err := optionalQueryValue(req, "providerModelMappingId")
		if err != nil {
			securityError(w, req, err)
			return
		}
		if mappingValue != "" {
			providerModelMappingID, err = positiveID(mappingValue)
			if err != nil {
				securityError(w, req, err)
				return
			}
		}
		data, err := m.TestResourceSelection(req.Context(), adminFrom(req), id, protocol, providerModelMappingID, requestMeta(req))
		adminResult(w, req, 200, data, err)
	})
	// @Summary 同步官方模型目录
	// @Tags 模型与资源
	// @Description 使用指定凭据从官方接口同步模型目录。当前接口适配器支持 OpenAI、Google、DeepSeek、智谱 AI、月之暗面和通义千问。创建缺失模型和映射，同编码模型更新上游名称；新模型默认启用，其他既有配置保持不变。HTTP 200 后仍需检查 data.ok 和 data.code。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=mgmt.ModelSyncResult}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/resources/{id}/sync-models [post]
	r.Post("/resources/{id}/sync-models", func(w http.ResponseWriter, req *http.Request) {
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		data, err := m.SyncResourceModels(req.Context(), adminFrom(req), id, requestMeta(req))
		adminResult(w, req, 200, data, err)
	})

	// @Summary 修改分组状态
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Accept json
	// @Param body body UpdateStatusRequest true "请求参数"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/groups/{id}/status [patch]
	r.Patch("/groups/{id}/status", statusEndpoint(m.SetGroupStatus))

	// @Summary 修改成员状态
	// @Tags 成员管理
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Accept json
	// @Param body body UpdateStatusRequest true "请求参数"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/members/{id}/status [patch]
	r.Patch("/members/{id}/status", statusEndpoint(m.SetMemberStatus))

	// @Summary 修改模型状态
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Accept json
	// @Param body body UpdateStatusRequest true "请求参数"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/models/{id}/status [patch]
	r.Patch("/models/{id}/status", statusEndpoint(m.SetModelStatus))

	// @Summary 修改服务商状态
	// @Tags 模型与资源
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "服务商 ID"
	// @Accept json
	// @Param body body UpdateStatusRequest true "请求参数"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/{id}/status [patch]
	r.Patch("/providers/{id}/status", statusEndpoint(m.SetProviderStatus))
	// @Summary 测试选定连接并启用服务商
	// @Tags 模型与资源
	// @Description 使用指定凭据、协议和模型映射执行一次连接测试；只有测试通过且配置在测试期间未变化时才启用服务商。HTTP 200 后仍需检查 data.ok 和 data.code。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "服务商 ID"
	// @Accept json
	// @Param body body ActivateProviderRequest true "连接测试选择"
	// @Success 200 {object} response{data=mgmt.ConnectionResult}
	// @Failure 400 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Failure 503 {object} response
	// @Router /api/v1/providers/{id}/activate [post]
	r.Post("/providers/{id}/activate", func(w http.ResponseWriter, req *http.Request) {
		input, ok := decodeRequest[ActivateProviderRequest](w, req)
		if !ok {
			return
		}
		id, err := routeID(req, "id")
		if err != nil {
			securityError(w, req, err)
			return
		}
		resourceID, _ := positiveID(input.ResourceID)
		mappingID := int64(0)
		if input.ProviderModelMappingID != "" {
			mappingID, _ = positiveID(input.ProviderModelMappingID)
		}
		data, err := m.ActivateProvider(req.Context(), adminFrom(req), id, mgmt.ProviderActivationSelection{
			ResourceID: resourceID, Protocol: input.Protocol, ProviderModelMappingID: mappingID,
		}, requestMeta(req))
		adminResult(w, req, http.StatusOK, data, err)
	})

	// @Summary 添加分组成员
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param memberId path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/groups/{id}/members/{memberId} [put]
	r.Put("/groups/{id}/members/{memberId}", relationEndpoint(m.SetGroupMember, "memberId", true))

	// @Summary 移除分组成员
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param memberId path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/groups/{id}/members/{memberId} [delete]
	r.Delete("/groups/{id}/members/{memberId}", relationEndpoint(m.SetGroupMember, "memberId", false))

	// @Summary 授予分组模型权限
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param modelId path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/groups/{id}/models/{modelId} [put]
	r.Put("/groups/{id}/models/{modelId}", relationEndpoint(m.SetGroupModel, "modelId", true))

	// @Summary 撤销分组模型权限
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param modelId path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Failure 422 {object} response
	// @Router /api/v1/groups/{id}/models/{modelId} [delete]
	r.Delete("/groups/{id}/models/{modelId}", relationEndpoint(m.SetGroupModel, "modelId", false))

	// @Summary 授予分组知识库检索权限
	// @Tags 分组与授权
	// @Description 分组内的成员和应用可用 Access Key 检索该知识库；要求分组启用且知识库未停用。
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param knowledgeBaseId path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Router /api/v1/groups/{id}/knowledge-bases/{knowledgeBaseId} [put]
	r.Put("/groups/{id}/knowledge-bases/{knowledgeBaseId}", relationEndpoint(m.SetGroupKnowledgeBase, "knowledgeBaseId", true))

	// @Summary 撤销分组知识库检索权限
	// @Tags 分组与授权
	// @Produce json
	// @Security AdminBearer
	// @Param id path string true "业务 ID（正整数字符串）"
	// @Param knowledgeBaseId path string true "业务 ID（正整数字符串）"
	// @Success 200 {object} response{data=UpdatedResponse}
	// @Header all {string} X-Request-ID "请求追踪 ID"
	// @Failure 400 {object} response
	// @Failure 503 {object} response
	// @Failure 401 {object} response
	// @Failure 404 {object} response
	// @Failure 409 {object} response
	// @Router /api/v1/groups/{id}/knowledge-bases/{knowledgeBaseId} [delete]
	r.Delete("/groups/{id}/knowledge-bases/{knowledgeBaseId}", relationEndpoint(m.SetGroupKnowledgeBase, "knowledgeBaseId", false))

}

// operationLogFilterQueryNames 是操作日志列表接受的可选过滤参数。
var operationLogFilterQueryNames = []string{"keyword", "type", "result"}

// operationLogFilter 读取操作日志过滤参数；关键字超长或结果取值非法时返回 INVALID_ARGUMENT。
func operationLogFilter(req *http.Request) (mgmt.OperationFilter, error) {
	keyword, err := optionalQueryValue(req, "keyword")
	if err != nil {
		return mgmt.OperationFilter{}, err
	}
	operationType, err := optionalQueryValue(req, "type")
	if err != nil {
		return mgmt.OperationFilter{}, err
	}
	result, err := optionalQueryValue(req, "result")
	if err != nil {
		return mgmt.OperationFilter{}, err
	}
	return mgmt.NewOperationFilter(keyword, operationType, result)
}
