package routing

import (
	"net/http"

	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
)

// Retryable handles the provider status policy only. The coordinator also
// checks the session lock, cancellation, wire state and remaining budget.
func Retryable(err *types.NewAPIError, task bool) bool {
	if err == nil || types.IsSkipRetryError(err) || operation_setting.IsAlwaysSkipRetryCode(err.GetErrorCode()) {
		return false
	}
	code := err.StatusCode
	if code/100 == 2 || operation_setting.IsAlwaysSkipRetryStatusCode(code) {
		return false
	}
	if task {
		// Task providers have historically retried non-2xx responses except
		// validation errors and timeouts, regardless of the HTTP retry ranges.
		return code != http.StatusBadRequest && code != http.StatusRequestTimeout
	}
	if types.IsChannelError(err) {
		return true
	}
	return code < 100 || code > 599 || operation_setting.ShouldRetryByStatusCode(code)
}

func BreakerFailure(err *types.NewAPIError) bool {
	if err == nil || err.IsRateLimited() || types.IsSkipRetryError(err) {
		return false
	}
	return types.IsChannelError(err) || err.StatusCode == http.StatusUnauthorized || err.StatusCode == http.StatusForbidden ||
		err.StatusCode == http.StatusRequestTimeout || err.StatusCode >= http.StatusInternalServerError
}
