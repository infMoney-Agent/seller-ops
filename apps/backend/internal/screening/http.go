package screening

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"seller-ops/backend/internal/screening/research/application"
	"seller-ops/backend/internal/screening/research/domain"
	researchinfra "seller-ops/backend/internal/screening/research/infrastructure"
	researchiface "seller-ops/backend/internal/screening/research/interfaces"
	"seller-ops/backend/internal/storage/gormrepo"
)

const ResearchRPCPrefix = researchiface.ResearchRPCPrefix

type Object = map[string]any
type identity struct {
	Tenant, User            int64
	Role                    string
	RequestKey, RequestHash string
}
type identityKey struct{}
type Config struct{ Secret, Storage string }

type service struct {
	gormStore *gormrepo.Store
	cfg       Config
}

func uuid() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func actor(r *http.Request) identity { return r.Context().Value(identityKey{}).(identity) }
func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func integer(v any) int64  { n, _ := strconv.ParseInt(str(v), 10, 64); return n }
func encoded(v any) []byte { b, _ := json.Marshal(v); return b }
func respond(w http.ResponseWriter, v any, e error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if e != nil {
		status := 500
		message := "初筛服务处理失败"
		var d domainError
		if errors.As(e, &d) {
			status = httpStatusForKind(d.kind)
			message = d.message
		} else if errors.Is(e, gorm.ErrRecordNotFound) {
			status = 404
			message = "资源不存在"
		} else if errors.Is(e, gorm.ErrDuplicatedKey) {
			status = 409
			message = "记录已存在"
		} else {
			log.Printf("screening request failed: %T", e)
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(Object{"code": http.StatusText(status), "message": message, "request_id": uuid()})
		return
	}
	json.NewEncoder(w).Encode(publicJSON(v))
}

func verifyIdentity(r *http.Request, secret string, now time.Time) (identity, error) {
	var a identity
	var e error
	a.User, e = strconv.ParseInt(r.Header.Get("x-seller-user"), 10, 64)
	if e != nil || a.User <= 0 {
		return a, unauthenticated("身份签名无效")
	}
	a.Tenant, e = strconv.ParseInt(r.Header.Get("x-seller-workspace"), 10, 64)
	if e != nil || a.Tenant <= 0 {
		return a, unauthenticated("身份签名无效")
	}
	a.Role = r.Header.Get("x-seller-role")
	if a.Role != "owner" && a.Role != "member" {
		return a, forbidden("工作区角色无效")
	}
	stamp := r.Header.Get("x-screening-time")
	ts, e := strconv.ParseInt(stamp, 10, 64)
	if e != nil || ts < now.Unix()-60 || ts > now.Unix()+60 {
		return a, unauthenticated("身份签名已过期")
	}
	message := strings.Join([]string{stamp, r.Method, r.URL.RequestURI(), r.Header.Get("x-seller-user"), r.Header.Get("x-seller-workspace"), a.Role}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(message))
	signature, e := hex.DecodeString(r.Header.Get("x-screening-signature"))
	if len(secret) < 32 || e != nil || !hmac.Equal(mac.Sum(nil), signature) {
		return a, unauthenticated("身份签名无效")
	}
	return a, nil
}
func (s *service) handler() http.Handler {
	mux := http.NewServeMux()
	s.registerImportsRPC(mux)
	s.registerScreeningRPC(mux)
	if s.gormStore != nil {
		uow := researchinfra.NewGORMUnitOfWork(s.gormStore.DB())
		researchSvc := application.NewService(uow, application.RealClock{})
		resolveActor := func(ctx context.Context) (application.Actor, error) {
			a, err := rpcActor(ctx)
			if err != nil {
				return application.Actor{}, domain.Unauthenticated("身份签名无效")
			}
			wsID, err := s.resolveWorkspaceID(ctx, a)
			if err != nil {
				return application.Actor{}, domain.Unavailable("无法解析工作区", err)
			}
			actorID := fmt.Sprintf("user-%d", a.User)
			return application.Actor{
				WorkspaceID: wsID,
				UserID:      a.User,
				ActorID:     actorID,
				DisplayName: actorID,
				Role:        a.Role,
			}, nil
		}
		researchConnect := researchiface.NewConnectHandler(researchSvc, resolveActor)
		researchConnect.Register(mux, s.authenticatedRPC)
		researchImportHTTP := researchiface.NewImportHTTPHandler(researchSvc, resolveActor)
		mux.Handle("POST /api/v1/research/imports/preview", s.authenticatedRPC(http.HandlerFunc(researchImportHTTP.ServePreview)))
	}
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(openAPIData)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		e := s.ping(ctx)
		if e != nil {
			w.WriteHeader(503)
			return
		}
		respond(w, Object{"status": "ok", "service": "screening-go"}, nil)
	})
	mux.HandleFunc("/api/v1/screening/", func(w http.ResponseWriter, r *http.Request) {
		a, e := verifyIdentity(r, s.cfg.Secret, time.Now())
		if e != nil {
			respond(w, nil, e)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, a))
		defer func() {
			if v := recover(); v != nil {
				log.Printf("screening panic: %T", v)
				respond(w, nil, internalFailure("服务处理失败"))
			}
		}()
		v, e := s.route(w, r)
		if v != nil || e != nil {
			if e == nil && r.Method == "POST" {
				if sub, ok := v.(*JobSubmission); ok && sub.JobID != "" && sub.State == "queued" {
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.Header().Set("Cache-Control", "no-store")
					w.WriteHeader(http.StatusAccepted)
				} else if result, ok := v.(map[string]any); ok && result["job_id"] != nil && result["state"] == "queued" {
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.Header().Set("Cache-Control", "no-store")
					w.WriteHeader(http.StatusAccepted)
				}
			}
			respond(w, v, e)
		}
	})
	return mux
}
