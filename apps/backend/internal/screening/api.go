package screening

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func buildIdempotencyHash(method, canonicalPath, rawQuery string, body Object) string {
	uri := "/api/v1/screening/" + strings.Trim(canonicalPath, "/")
	rawQuery = strings.TrimPrefix(rawQuery, "?")
	if rawQuery != "" {
		uri += "?" + rawQuery
	}
	if method == "DELETE" {
		return shaDigest([]byte("DELETE " + uri))
	}
	return shaDigest(append([]byte(method+" "+uri+"\n"), encoded(body)...))
}

func (s *service) route(w http.ResponseWriter, r *http.Request) (any, error) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/screening/"), "/")
	parts := strings.Split(path, "/")
	a := actor(r)
	ctx := r.Context()
	if r.Method == "POST" && path == "imports" {
		return s.upload(w, r)
	}
	if r.Method == "GET" && len(parts) == 3 && parts[0] == "imports" && (parts[2] == "source" || parts[2] == "errors") {
		if err := s.validResourceID(parts[1]); err != nil {
			return nil, err
		}
		if _, err := s.getImport(ctx, a, parts[1]); err != nil {
			return nil, err
		}
		return s.importDownload(w, r, parts[1], parts[2])
	}
	if r.Method == "GET" && len(parts) == 3 && parts[0] == "exports" && parts[2] == "download" {
		if err := s.validResourceID(parts[1]); err != nil {
			return nil, err
		}
		return s.gormExportDownload(w, r, parts[1])
	}
	return nil, notFound("初筛接口不存在")
}

func (s *service) getProductUsecase(ctx context.Context, a identity, id string) (any, error) {
	return s.gormGetProductUsecase(ctx, a, id)
}
func (s *service) getProductFamilyUsecase(ctx context.Context, a identity, id string, query url.Values) (any, error) {
	return s.gormGetProductFamilyUsecase(ctx, a, id, query)
}
func (s *service) getProductMonthlyUsecase(ctx context.Context, a identity, id string, query url.Values) (any, error) {
	return s.gormGetProductMonthlyUsecase(ctx, a, id, query)
}
func (s *service) listProductObservationsUsecase(ctx context.Context, a identity, id string, query url.Values) (any, error) {
	return s.gormListProductObservationsUsecase(ctx, a, id, query)
}
func (s *service) getProductObservationSourceUsecase(ctx context.Context, a identity, id, rowID string) (any, error) {
	return s.gormGetProductObservationSourceUsecase(ctx, a, id, rowID)
}
func (s *service) listProductHistoryUsecase(ctx context.Context, a identity, id string, query url.Values) (any, error) {
	return s.gormListProductHistoryUsecase(ctx, a, id, query)
}
func (s *service) listProductReferencesUsecase(ctx context.Context, a identity, id string) (any, error) {
	return s.gormListProductReferencesUsecase(ctx, a, id)
}
func (s *service) listProductProfitScenariosUsecase(ctx context.Context, a identity, id string, query url.Values) (any, error) {
	return s.gormListProductProfitScenariosUsecase(ctx, a, id, query)
}
func (s *service) listParentMonthlyUsecase(ctx context.Context, a identity, query url.Values) (any, error) {
	return s.gormListParentMonthlyUsecase(ctx, a, query)
}
func (s *service) listMonthsUsecase(ctx context.Context, a identity) (any, error) {
	return s.gormListMonthsUsecase(ctx, a)
}
func (s *service) listReviewBatchesUsecase(ctx context.Context, a identity, query url.Values) (any, error) {
	return s.gormListReviewBatchesPersisted(ctx, a, query)
}
func (s *service) getReviewBatchUsecase(ctx context.Context, a identity, id string) (any, error) {
	return s.gormGetReviewBatchUsecase(ctx, a, id)
}
func (s *service) listConfigsUsecase(ctx context.Context, a identity, kind string) (any, error) {
	return s.gormListConfigsPersisted(ctx, a, kind)
}
func (s *service) createScreenRunUsecase(ctx context.Context, a identity, cmd EnqueueScreenCommand) (*JobSubmission, error) {
	return s.gormEnqueueScreen(ctx, a, cmd, "")
}

func (s *service) validateMutationBody(body Object) error {
	return validateMutationBody(body, true)
}

func validateMutationBody(body Object, numericIDs ...bool) error {
	for _, key := range []string{"expected_data_revision", "expected_review_revision", "expected_monthly_revision"} {
		if raw, present := body[key]; present {
			if raw == nil && key == "expected_monthly_revision" {
				continue
			}
			number, ok := raw.(json.Number)
			if !ok {
				return invalid("版本必须是非负整数")
			}
			if n, e := strconv.ParseInt(string(number), 10, 64); e != nil || n < 0 {
				return invalid("版本必须是非负整数")
			}
		}
	}
	for _, key := range []string{"product_id", "monthly_id", "template_id", "reference_product_id"} {
		if raw := body[key]; raw != nil {
			id, ok := raw.(string)
			valid := ok && uuidPattern.MatchString(id)
			if !valid && ok && len(numericIDs) > 0 && numericIDs[0] {
				n, e := strconv.ParseUint(id, 10, 64)
				valid = e == nil && n > 0 && strconv.FormatUint(n, 10) == id
			}
			if !valid {
				return invalid("商品或引用ID无效")
			}
		}
	}

	return nil
}

func queryPage(params url.Values) (int, int) {
	p, _ := strconv.Atoi(params.Get("page"))
	n, _ := strconv.Atoi(params.Get("page_size"))
	return normalizeImportPage(p, n)
}
func cloneQuery(params url.Values) url.Values {
	out := url.Values{}
	for k, v := range params {
		out[k] = append([]string{}, v...)
	}
	return out
}
