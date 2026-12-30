package operations

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	domain "seller-ops/backend/internal/domain/operations"
	"seller-ops/backend/internal/rpctrace"
	commonv1 "seller-ops/contracts/sellerops/common/v1"
	ecomv1 "seller-ops/contracts/sellerops/ecom/v1"
	"seller-ops/contracts/sellerops/ecom/v1/ecomv1connect"
	"seller-ops/rpccompat"
)

const RPCPrefix = "/sellerops.ecom.v1.EcomService/"

type rpcUserKey struct{}

// ecomRPCError 将领域错误与上下文取消错误映射为 Connect RPC 错误。
func ecomRPCError(err error) *connect.Error {
	status, message := 502, "外部服务处理失败，请检查配置或稍后重试"
	var de domain.Error
	if errors.As(err, &de) {
		status, message = de.Status, de.Message
	}
	code := connect.CodeUnavailable
	switch status {
	case 401:
		code = connect.CodeUnauthenticated
	case 403:
		code = connect.CodePermissionDenied
	case 404:
		code = connect.CodeNotFound
	case 409:
		code = connect.CodeAborted
	case 400, 422:
		code = connect.CodeInvalidArgument
	case 413:
		code = connect.CodeResourceExhausted
	}
	if errors.Is(err, context.Canceled) {
		code = connect.CodeCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		code = connect.CodeDeadlineExceeded
	}
	out := connect.NewError(code, errors.New(message))
	var id [16]byte
	_, _ = rand.Read(id[:])
	detail, _ := connect.NewErrorDetail(&commonv1.ErrorDetail{Reason: fmt.Sprintf("HTTP_%d", status), RequestId: hex.EncodeToString(id[:])})
	if detail != nil {
		out.AddDetail(detail)
	}
	return out
}

// registerRPC 注册 EcomService Connect RPC 路由与 HMAC 鉴权中间件。
func (h *Handler) registerRPC(mux *http.ServeMux) {
	path, handler := ecomv1connect.NewEcomServiceHandler(
		h,
		connect.WithReadMaxBytes(160*1024),
		connect.WithInterceptors(rpctrace.Interceptor("ecom")),
	)
	writer := connect.NewErrorWriter()
	mux.Handle(path, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w.Header().Set("Cache-Control", "no-store")
		ident, err := h.authenticate(r)
		if err != nil {
			rpcErr := ecomRPCError(err)
			rpctrace.LogAuthFailure("ecom", w, r, start, rpcErr)
			_ = writer.Write(w, r, rpcErr)
			return
		}
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), rpcUserKey{}, ident)))
	}))
}

// ecomQueryValues 将 Proto 查询对象转换为标准 url.Values。
func ecomQueryValues(q *ecomv1.EcomQuery) url.Values {
	v := url.Values{}
	if q == nil {
		return v
	}
	m := q.ProtoReflect()
	fields := m.Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		if !f.IsList() {
			continue
		}
		list := m.Get(f).List()
		for j := 0; j < list.Len(); j++ {
			v.Add(string(f.Name()), list.Get(j).String())
		}
	}
	for k, x := range q.Extra {
		v[k] = append(v[k], x.Values...)
	}
	return v
}

// ecomRPCUser 从请求上下文提取已鉴权用户及工作区并校验请求体大小。
func ecomRPCUser(ctx context.Context, body proto.Message) (rpcIdentity, error) {
	ident, ok := ctx.Value(rpcUserKey{}).(rpcIdentity)
	if !ok || ident.UserID <= 0 || ident.WorkspaceID <= 0 {
		return rpcIdentity{}, domain.NewError(401, "请先登录")
	}
	if body != nil && body.ProtoReflect().IsValid() && proto.Size(body) > 64*1024 {
		return rpcIdentity{}, domain.NewError(413, "请求内容过大")
	}
	return ident, nil
}

// ecomRPCRequest 提取已鉴权用户并将 Proto 请求体转为通用映射。
func ecomRPCRequest(ctx context.Context, body proto.Message) (rpcIdentity, domain.Obj, error) {
	user, err := ecomRPCUser(ctx, body)
	if err != nil {
		return rpcIdentity{}, nil, err
	}
	b := domain.Obj{}
	if body != nil && body.ProtoReflect().IsValid() {
		if body.ProtoReflect().Descriptor().FullName() == "google.protobuf.Struct" {
			raw, ok := body.(interface{ AsMap() map[string]any })
			if !ok {
				return rpcIdentity{}, nil, domain.NewError(422, "请求结构无效")
			}
			b = raw.AsMap()
		} else {
			b, err = rpccompat.Legacy(body)
			if err != nil {
				return rpcIdentity{}, nil, domain.NewError(422, "请求结构无效")
			}
		}
	}
	if len(domain.JSONBytes(b)) > 64*1024 {
		return rpcIdentity{}, nil, domain.NewError(413, "请求内容过大")
	}
	return user, b, nil
}

// ecomRPCResponse 将用例返回数据投影为兼容 Proto 响应。
func ecomRPCResponse[T any, PT interface {
	*T
	proto.Message
}](out PT, value any, err error) (*connect.Response[T], error) {
	if err != nil {
		return nil, ecomRPCError(err)
	}
	if err = rpccompat.FromLegacy(out, domain.Obj{"data": value}); err != nil {
		return nil, ecomRPCError(err)
	}
	return connect.NewResponse(out), nil
}

// listingToProto 将文案结果映射为 Proto ListingResult。
func listingToProto(v domain.Obj) *ecomv1.ListingResult {
	counts := map[string]int64{}
	if raw, ok := v["character_counts"].(domain.Obj); ok {
		for k, val := range raw {
			counts[k] = int64(domain.Number(val))
		}
	}
	return &ecomv1.ListingResult{
		AsinReference:   proto.String(domain.Text(v["asin_reference"])),
		Marketplace:     proto.String(domain.Text(v["marketplace"])),
		Language:        proto.String(domain.Text(v["language"])),
		Title:           proto.String(domain.Text(v["title"])),
		Description:     proto.String(domain.Text(v["description"])),
		APlusDraft:      proto.String(domain.Text(v["a_plus_draft"])),
		BulletPoints:    domain.StringsList(v["bullet_points"]),
		SearchTerms:     domain.StringsList(v["search_terms"]),
		SubjectMatter:   domain.StringsList(v["subject_matter"]),
		SeoScore:        proto.Float64(domain.Number(v["seo_score"])),
		CharacterCounts: counts,
	}
}

// ListListingLanguages 返回受支持的文案输出语言列表。
func (h *Handler) ListListingLanguages(ctx context.Context, req *connect.Request[ecomv1.ListListingLanguagesRequest]) (*connect.Response[ecomv1.ListListingLanguagesResponse], error) {
	if _, err := ecomRPCUser(ctx, req.Msg.Body); err != nil {
		return nil, ecomRPCError(err)
	}
	return connect.NewResponse(&ecomv1.ListListingLanguagesResponse{
		Data: &ecomv1.LanguageResult{Languages: domain.Languages},
	}), nil
}

// GenerateListing 处理新商品文案生成 RPC。
func (h *Handler) GenerateListing(ctx context.Context, req *connect.Request[ecomv1.GenerateListingRequest]) (*connect.Response[ecomv1.GenerateListingResponse], error) {
	_, body, err := ecomRPCRequest(ctx, req.Msg.Body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	value, err := h.app.GenerateListing(ctx, body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	return connect.NewResponse(&ecomv1.GenerateListingResponse{Data: listingToProto(value)}), nil
}

// OptimizeListing 处理存量商品文案优化 RPC。
func (h *Handler) OptimizeListing(ctx context.Context, req *connect.Request[ecomv1.OptimizeListingRequest]) (*connect.Response[ecomv1.OptimizeListingResponse], error) {
	_, body, err := ecomRPCRequest(ctx, req.Msg.Body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	value, err := h.app.OptimizeListing(ctx, body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	return connect.NewResponse(&ecomv1.OptimizeListingResponse{Data: listingToProto(value)}), nil
}

// OptimizeAds 处理广告活动优化分析 RPC。
func (h *Handler) OptimizeAds(ctx context.Context, req *connect.Request[ecomv1.OptimizeAdsRequest]) (*connect.Response[ecomv1.OptimizeAdsResponse], error) {
	if _, err := ecomRPCUser(ctx, req.Msg.Body); err != nil {
		return nil, ecomRPCError(err)
	}
	query := ecomQueryValues(req.Msg.Query)
	value, err := h.app.OptimizeAdsRequest(ctx, query.Get("platform"), query.Get("target_acos"))
	return ecomRPCResponse(&ecomv1.OptimizeAdsResponse{}, value, err)
}

// ListMonitors 处理商品监控列表查询 RPC。
func (h *Handler) ListMonitors(ctx context.Context, req *connect.Request[ecomv1.ListMonitorsRequest]) (*connect.Response[ecomv1.ListMonitorsResponse], error) {
	user, err := ecomRPCUser(ctx, req.Msg.Body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	value, err := h.app.ListMonitors(ctx, user)
	return ecomRPCResponse(&ecomv1.ListMonitorsResponse{}, value, err)
}

// AddMonitor 处理新增或更新商品监控 RPC。
func (h *Handler) AddMonitor(ctx context.Context, req *connect.Request[ecomv1.AddMonitorRequest]) (*connect.Response[ecomv1.AddMonitorResponse], error) {
	user, body, err := ecomRPCRequest(ctx, req.Msg.Body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	value, err := h.app.AddMonitor(ctx, user, body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	return connect.NewResponse(&ecomv1.AddMonitorResponse{
		Data: &ecomv1.MonitorActionResult{
			Status: proto.String(domain.Text(value["status"])),
			Asin:   proto.String(domain.Text(value["asin"])),
		},
	}), nil
}

// RemoveMonitor 处理删除商品监控 RPC。
func (h *Handler) RemoveMonitor(ctx context.Context, req *connect.Request[ecomv1.RemoveMonitorRequest]) (*connect.Response[ecomv1.RemoveMonitorResponse], error) {
	user, err := ecomRPCUser(ctx, req.Msg.Body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	value, err := h.app.RemoveMonitor(ctx, user, req.Msg.GetAsin())
	if err != nil {
		return nil, ecomRPCError(err)
	}
	return connect.NewResponse(&ecomv1.RemoveMonitorResponse{
		Data: &ecomv1.MonitorActionResult{
			Status: proto.String(domain.Text(value["status"])),
			Asin:   proto.String(domain.Text(value["asin"])),
		},
	}), nil
}

// ListSnapshots 处理商品历史监控快照查询 RPC。
func (h *Handler) ListSnapshots(ctx context.Context, req *connect.Request[ecomv1.ListSnapshotsRequest]) (*connect.Response[ecomv1.ListSnapshotsResponse], error) {
	user, err := ecomRPCUser(ctx, req.Msg.Body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	query := ecomQueryValues(req.Msg.Query)
	value, err := h.app.ListSnapshots(ctx, user, req.Msg.GetAsin(), query.Get("limit"))
	return ecomRPCResponse(&ecomv1.ListSnapshotsResponse{}, value, err)
}

// CreateSnapshot 处理手动触发单次监控快照采集 RPC。
func (h *Handler) CreateSnapshot(ctx context.Context, req *connect.Request[ecomv1.CreateSnapshotRequest]) (*connect.Response[ecomv1.CreateSnapshotResponse], error) {
	user, err := ecomRPCUser(ctx, req.Msg.Body)
	if err != nil {
		return nil, ecomRPCError(err)
	}
	value, err := h.app.CreateSnapshot(ctx, user, req.Msg.GetAsin())
	return ecomRPCResponse(&ecomv1.CreateSnapshotResponse{}, value, err)
}
