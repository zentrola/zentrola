package http

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	billingapp "github.com/zentrola/zentrola/internal/application/billing"
	gw "github.com/zentrola/zentrola/internal/application/gateway"
	mgmt "github.com/zentrola/zentrola/internal/application/management"
	appsec "github.com/zentrola/zentrola/internal/application/security"
	usageapp "github.com/zentrola/zentrola/internal/application/usage"
)

type applicationErrorMapping struct {
	err     error
	status  int
	code    string
	message string
}

var managementErrorMappings = []applicationErrorMapping{
	{mgmt.ErrConflict, http.StatusConflict, "CONFLICT", "The request conflicts with the current state."},
	{mgmt.ErrMemberAccessKeyRequired, http.StatusConflict, "MEMBER_ACCESS_KEY_REQUIRED", "Create an access key before enabling the member."},
	{mgmt.ErrApplicationKeyRequired, http.StatusConflict, "APPLICATION_KEY_REQUIRED", "Create an App Key before enabling the application."},
	{mgmt.ErrSubscriptionAccountExists, http.StatusConflict, "SUBSCRIPTION_ACCOUNT_ALREADY_EXISTS", "A credential for this subscription account already exists."},
	{mgmt.ErrCredential, http.StatusUnprocessableEntity, "CREDENTIAL_UNRECOVERABLE", "Replace the resource credential before enabling it."},
	{mgmt.ErrProvider, http.StatusConflict, "PROVIDER_UNAVAILABLE", "Provider is unavailable."},
	{mgmt.ErrProviderCredentialRequired, http.StatusConflict, "PROVIDER_CREDENTIAL_REQUIRED", "Configure a provider credential before enabling the provider."},
	{mgmt.ErrProviderConnectionTestFailed, http.StatusConflict, "PROVIDER_CONNECTION_TEST_FAILED", "An effective provider credential must pass a connection test before enabling the provider."},
	{mgmt.ErrProviderModelMappingRequired, http.StatusConflict, "PROVIDER_MODEL_MAPPING_REQUIRED", "Configure a mapping to an active model before enabling the provider."},
	{mgmt.ErrModelSyncCredentialRequired, http.StatusConflict, "MODEL_SYNC_CREDENTIAL_REQUIRED", "Configure a provider credential before synchronizing models."},
	{mgmt.ErrCredentialExportUnsupported, http.StatusConflict, "CREDENTIAL_EXPORT_UNSUPPORTED", "Only OpenAI personal subscription credentials can be exported."},
	{mgmt.ErrResetCreditUnsupported, http.StatusConflict, "RESET_CREDIT_UNSUPPORTED", "Only OpenAI personal subscriptions support rate-limit reset credits."},
	{mgmt.ErrQuotaRefreshUnsupported, http.StatusConflict, "QUOTA_REFRESH_UNSUPPORTED", "Only subscription resources support quota refresh."},
	{mgmt.ErrEmbeddingModelSingleProvider, http.StatusConflict, "EMBEDDING_MODEL_SINGLE_PROVIDER", "An embedding model can be served by only one provider. Remove its other provider mappings first."},
	{mgmt.ErrEmbeddingModelInUse, http.StatusConflict, "EMBEDDING_MODEL_IN_USE", "The embedding model is used by a knowledge base. Switch those knowledge bases to another model first."},
	{mgmt.ErrRerankModelInUse, http.StatusConflict, "RERANK_MODEL_IN_USE", "The rerank model is used by a knowledge base. Switch those knowledge bases to another model first."},
	{mgmt.ErrVisionModelInUse, http.StatusConflict, "VISION_MODEL_IN_USE", "The chat model is used as the vision model of a knowledge base. Switch those knowledge bases to another model first."},
}

// securityError 是管理 API 的统一应用错误出口。错误语义属于 application，
// HTTP 状态码、稳定响应 code 与面向客户端的消息只在 transport 层维护。
func securityError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, usageapp.ErrUpstreamQuotaForbidden) {
		writeJSON(w, r, http.StatusForbidden, response{Code: "FORBIDDEN", Message: "Quota access is not permitted."})
		return
	}
	var gatewayFailure *gw.Failure
	if errors.As(err, &gatewayFailure) {
		writeJSON(w, r, gatewayFailure.Status, response{Code: gatewayFailure.Code, Message: gatewayFailure.Message})
		return
	}
	var missing *missingRequiredParameterError
	if errors.As(err, &missing) {
		writeJSON(w, r, http.StatusBadRequest, response{
			Code:    "MISSING_REQUIRED_PARAMETER",
			Message: missing.Error(),
			Data:    map[string]string{"field": missing.Field},
		})
		return
	}
	var locked *appsec.AccountLockedError
	if errors.As(err, &locked) {
		remaining := time.Until(locked.LockedUntil)
		seconds := max(1, int64((remaining+time.Second-1)/time.Second))
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		writeJSON(w, r, http.StatusTooManyRequests, response{
			Code: "ACCOUNT_LOCKED", Message: "Account temporarily locked.",
			Data: LoginLockResponse{LockedUntil: locked.LockedUntil.UTC(), RetryAfterSeconds: seconds},
		})
		return
	}
	status, code, message := applicationErrorStatus(err)
	writeJSON(w, r, status, response{Code: code, Message: message})
}

// applicationErrorStatus 把普通应用错误映射为 HTTP 状态码、稳定 code 与消息；
// 也用于批量接口里逐项返回的错误。
func applicationErrorStatus(err error) (status int, code, message string) {
	status, code, message = http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "Service unavailable."
	switch {
	case errors.Is(err, appsec.ErrCurrentPassword):
		status, code, message = http.StatusForbidden, "CURRENT_PASSWORD_INCORRECT", "Current password is incorrect."
	case errors.Is(err, appsec.ErrAlreadyInitialized):
		status, code, message = http.StatusConflict, "ALREADY_INITIALIZED", "Administrator setup is already complete."
	case errors.Is(err, appsec.ErrMemberNameExists):
		status, code, message = http.StatusConflict, "MEMBER_NAME_ALREADY_EXISTS", "A member with this name already exists."
	case errors.Is(err, appsec.ErrMemberDisabled):
		status, code, message = http.StatusConflict, "MEMBER_DISABLED", "The member is disabled. Enable the member before issuing a Key."
	case errors.Is(err, appsec.ErrMemberAccessKeyRequired):
		status, code, message = http.StatusConflict, "MEMBER_ACCESS_KEY_REQUIRED", "Create an access key before enabling the member."
	case errors.Is(err, appsec.ErrUnauthenticated):
		status, code, message = http.StatusUnauthorized, "UNAUTHENTICATED", "Authentication failed."
	case errors.Is(err, appsec.ErrForbidden):
		status, code, message = http.StatusForbidden, "FORBIDDEN", "Permission denied."
	case errors.Is(err, appsec.ErrInvalidArgument):
		status, code, message = http.StatusBadRequest, "INVALID_ARGUMENT", "Invalid request parameter."
	case errors.Is(err, appsec.ErrNotFound):
		status, code, message = http.StatusNotFound, "NOT_FOUND", "Object not found."
	case errors.Is(err, billingapp.ErrExportTooLarge):
		status, code, message = http.StatusUnprocessableEntity, "EXPORT_TOO_LARGE", "Narrow the filters before exporting."
	default:
		for _, mapping := range knowledgeMappings {
			if errors.Is(err, mapping.err) {
				status, code, message = mapping.status, mapping.code, mapping.message
				break
			}
		}
	}
	return status, code, message
}
