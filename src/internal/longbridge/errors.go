package longbridge

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	lbhttp "github.com/longbridge/openapi-go/http"
	"github.com/longbridge/openapi-go/oauth"
)

type longbridgeError struct {
	msg   string
	cause error
}

func (e *longbridgeError) Error() string { return e.msg }
func (e *longbridgeError) Unwrap() error { return e.cause }

func wrapError(err error) error {
	if err == nil {
		return nil
	}
	return &longbridgeError{
		msg:   FormatChineseError(err),
		cause: err,
	}
}

func errorReason(err error) string {
	if err == nil {
		return ""
	}
	var ae *lbhttp.ApiError
	if errors.As(err, &ae) && strings.TrimSpace(ae.Message) != "" {
		return strings.TrimSpace(ae.Message)
	}
	return err.Error()
}

var fatalErrorKeywords = []string{
	"expired",
	"invalid token",
	"unauthorized",
	"rate limit",
	"too many",
	"timeout",
	"timed out",
	"connect",
	"network",
}

// IsFatalError reports whether err is an authentication, authorization,
// rate-limit, region-restriction, cancellation, timeout, or network failure
// where per-symbol fallback must NOT be attempted.
func IsFatalError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, oauth.ErrNoToken) || errors.Is(err, oauth.ErrTokenCleared) {
		return true
	}
	var revErr *oauth.RevokeError
	if errors.As(err, &revErr) {
		return true
	}
	var regErr *lbhttp.RegionRestrictedError
	var hkErr *lbhttp.HongKongRestrictedError
	if errors.As(err, &regErr) || errors.As(err, &hkErr) {
		return true
	}
	var ae *lbhttp.ApiError
	if errors.As(err, &ae) {
		if ae.HttpStatus == 401 || ae.HttpStatus == 403 || ae.HttpStatus == 429 || ae.Code == lbhttp.CodeGatewayRateLimited {
			return true
		}
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range fatalErrorKeywords {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

// FormatChineseError converts a Longbridge/network error into a clear Chinese message
// without exposing credentials or tokens.
func FormatChineseError(err error) string {
	if err == nil {
		return ""
	}
	const prefix = "[长桥 API 错误] "

	var revErr *oauth.RevokeError
	if errors.As(err, &revErr) {
		detail := fmt.Sprintf("长桥 OAuth 2.0 授权已失效或被撤销（http_status=%d", revErr.StatusCode)
		if revErr.Code != "" {
			detail += fmt.Sprintf(", code=%s", revErr.Code)
		}
		detail += "），请重新完成 OAuth 授权或改用 API Key 凭证。"
		if revErr.Description != "" {
			detail += " " + revErr.Description
		}
		return prefix + detail
	}
	if errors.Is(err, oauth.ErrNoToken) || errors.Is(err, oauth.ErrTokenCleared) {
		return prefix + "长桥 OAuth 2.0 未检测到有效令牌或令牌已被清除，请重新完成 OAuth 授权或配置 API Key 凭证。"
	}

	var regErr *lbhttp.RegionRestrictedError
	if errors.As(err, &regErr) {
		return fmt.Sprintf("%s当前账号所属数据中心（%s）不支持访问接口 %s（要求 %s 区域）。",
			prefix, regErr.Current, regErr.Path, regErr.Required)
	}
	var hkErr *lbhttp.HongKongRestrictedError
	if errors.As(err, &hkErr) {
		return prefix + "当前香港账号不支持访问该长桥接口（请勿重试）。"
	}

	var ae *lbhttp.ApiError
	hasAPI := errors.As(err, &ae)
	msgLower := strings.ToLower(err.Error())
	if hasAPI && ae.Message != "" {
		msgLower = strings.ToLower(ae.Message)
	}

	var detail string
	switch {
	case (hasAPI && (ae.HttpStatus == 401 || ae.HttpStatus == 403)) ||
		strings.Contains(msgLower, "invalid token") ||
		strings.Contains(msgLower, "unauthorized") ||
		(strings.Contains(msgLower, "token") && strings.Contains(msgLower, "expired")):
		detail = "长桥 Access Token 已过期、无效或权限不足。请前往长桥开放平台重新生成 LONGBRIDGE_ACCESS_TOKEN，或重新完成 OAuth 授权。"
	case (hasAPI && (ae.HttpStatus == 429 || ae.Code == lbhttp.CodeGatewayRateLimited)) ||
		strings.Contains(msgLower, "rate limit") ||
		strings.Contains(msgLower, "too many") ||
		strings.Contains(msgLower, "frequency"):
		detail = "触发长桥 OpenAPI 请求频率限制（限流），请稍后重试或减少高频调用。"
	case errors.Is(err, context.Canceled):
		detail = "长桥请求已取消。"
	case errors.Is(err, context.DeadlineExceeded) ||
		isNetError(err) ||
		strings.Contains(msgLower, "timeout") ||
		strings.Contains(msgLower, "timed out") ||
		strings.Contains(msgLower, "connect") ||
		strings.Contains(msgLower, "network"):
		detail = "连接长桥 OpenAPI 网络超时或连接失败，请检查网络环境或代理设置后重试。"
	case hasAPI:
		detail = fmt.Sprintf("调用长桥接口失败（http_status=%d, code=%d）：%s", ae.HttpStatus, ae.Code, ae.Message)
	default:
		detail = fmt.Sprintf("调用长桥接口失败：%s", err.Error())
	}

	if hasAPI && ae.TraceID != "" {
		detail += fmt.Sprintf("（trace_id=%s）", ae.TraceID)
	}
	return prefix + detail
}

func isNetError(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr)
}
