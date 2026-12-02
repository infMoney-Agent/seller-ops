package interfaces

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	commonv1 "seller-ops/contracts/sellerops/common/v1"
)

func TestSignedIdentity(t *testing.T) {
	now := time.Unix(1700000000, 0)
	secret := strings.Repeat("s", 32)
	r := httptest.NewRequest("GET", "http://screening/api/v1/screening/products?page=2", nil)
	r.Header.Set("x-seller-user", "7")
	r.Header.Set("x-seller-workspace", "9")
	r.Header.Set("x-seller-role", "owner")
	stamp := fmt.Sprint(now.Unix())
	r.Header.Set("x-screening-time", stamp)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strings.Join([]string{stamp, "GET", r.URL.RequestURI(), "7", "9", "owner"}, "\n")))
	r.Header.Set("x-screening-signature", hex.EncodeToString(mac.Sum(nil)))
	a, e := verifyIdentity(r, secret, now)
	if e != nil || a.Tenant != 9 || a.User != 7 {
		t.Fatalf("valid request: %v", e)
	}
	r.Header.Set("x-seller-workspace", "10")
	if _, e = verifyIdentity(r, secret, now); e == nil {
		t.Fatal("forged workspace accepted")
	}
	r.Header.Set("x-seller-workspace", "9")
	r.URL.RawQuery = "page=3"
	if _, e = verifyIdentity(r, secret, now); e == nil {
		t.Fatal("changed query accepted")
	}
	r.URL.RawQuery = "page=2"
	if _, e = verifyIdentity(r, secret, now.Add(61*time.Second)); e == nil {
		t.Fatal("expired signature accepted")
	}
}

func TestDomainErrorTransportMappings(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantCode   connect.Code
		wantReason string
		wantHTTP   int
	}{
		{"unauthenticated", unauthenticated("未登录"), connect.CodeUnauthenticated, "UNAUTHENTICATED", http.StatusUnauthorized},
		{"forbidden", forbidden("无权限"), connect.CodePermissionDenied, "PERMISSION_DENIED", http.StatusForbidden},
		{"not_found", notFound("不存在"), connect.CodeNotFound, "NOT_FOUND", http.StatusNotFound},
		{"conflict", conflict("版本冲突"), connect.CodeAborted, "CONFLICT", http.StatusConflict},
		{"payload_too_large", payloadTooLarge("超限"), connect.CodeResourceExhausted, "PAYLOAD_TOO_LARGE", http.StatusRequestEntityTooLarge},
		{"validation", invalid("参数错误"), connect.CodeInvalidArgument, "INVALID_ARGUMENT", http.StatusUnprocessableEntity},
		{"internal", internalFailure("内部失败"), connect.CodeInternal, "INTERNAL", http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rpcErr := rpcError(tc.err)
			if rpcErr.Code() != tc.wantCode {
				t.Fatalf("rpc code = %v, want %v", rpcErr.Code(), tc.wantCode)
			}
			details := rpcErr.Details()
			if len(details) != 1 {
				t.Fatalf("expected 1 error detail, got %d", len(details))
			}
			msg, err := details[0].Value()
			if err != nil {
				t.Fatal(err)
			}
			detail, ok := msg.(*commonv1.ErrorDetail)
			if !ok || detail.Reason != tc.wantReason || detail.RequestId == "" {
				t.Fatalf("unexpected error detail: %#v", msg)
			}

			rec := httptest.NewRecorder()
			respond(rec, nil, tc.err)
			if rec.Code != tc.wantHTTP {
				t.Fatalf("http status = %d, want %d", rec.Code, tc.wantHTTP)
			}
		})
	}
}
