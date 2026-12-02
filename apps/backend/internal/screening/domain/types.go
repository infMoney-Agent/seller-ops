package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"seller-ops/backend/internal/screening/data"
)

const (
	GoEngine = "go-v1"
	goEngine = GoEngine
)

type Object = map[string]any

type Identity struct {
	Tenant, User            int64
	Role                    string
	RequestKey, RequestHash string
}

type Config struct {
	Secret  string
	Storage string
}

type normalizationConfig struct {
	Aliases   map[string][]string `json:"ALIASES"`
	Simple    map[string]string   `json:"SIMPLE"`
	Materials [][2]string         `json:"MATERIALS"`
}

var normalConfig normalizationConfig

func init() {
	if e := json.Unmarshal(data.Normalization, &normalConfig); e != nil {
		panic(e)
	}
}

var (
	UUIDPattern      = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	ASINPattern      = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	DecimalPattern   = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,6})?$`)
	ParameterColumns = []string{
		"parent_asin", "material",
		"product_length_cm", "product_width_cm", "product_height_cm",
		"weight_g", "package_weight_g", "package_length_cm", "package_width_cm", "package_height_cm",
		"units_per_pack", "carton_units", "carton_weight_g", "carton_length_cm", "carton_width_cm", "carton_height_cm",
	}
	uuidPattern      = UUIDPattern
	asinPattern      = ASINPattern
	decimalPattern   = DecimalPattern
	parameterColumns = ParameterColumns
)

func containsColumn(columns []string, key string) bool {
	for _, column := range columns {
		if key == column {
			return true
		}
	}
	return false
}

func ratCompare(a, b string) int {
	x, okX := new(big.Rat).SetString(strings.TrimSpace(a))
	y, okY := new(big.Rat).SetString(strings.TrimSpace(b))
	if !okX || !okY {
		return 0
	}
	return x.Cmp(y)
}

func UUID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func Str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func str(v any) string { return Str(v) }

func Integer(v any) int64 {
	n, _ := strconv.ParseInt(Str(v), 10, 64)
	return n
}

func integer(v any) int64 { return Integer(v) }

func Encoded(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func encoded(v any) []byte { return Encoded(v) }

func SHA256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func DecodeObject(raw []byte) Object { return decodeObject(raw) }

func NullableString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

func nullableString(s string) any { return NullableString(s) }

func StringValue(s *string) string { return stringValue(s) }

func OptionalImportString(raw any) *string {
	if raw == nil {
		return nil
	}
	v := strings.TrimSpace(Str(raw))
	if v == "" {
		return nil
	}
	return &v
}

func optionalImportString(raw any) *string { return OptionalImportString(raw) }

func ParseNonnegativeInt(raw string) (int64, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return 0, fmt.Errorf("empty")
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("negative or invalid")
	}
	return n, nil
}

func parseNonnegativeInt(raw string) (int64, error) { return ParseNonnegativeInt(raw) }

func NormalizeImportPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 50
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

func ValidateMutationBody(body Object, numericIDs ...bool) error {
	for _, key := range []string{"expected_data_revision", "expected_review_revision", "expected_monthly_revision"} {
		if raw, present := body[key]; present {
			if raw == nil && key == "expected_monthly_revision" {
				continue
			}
			number, ok := raw.(json.Number)
			if !ok {
				return Invalid("版本必须是非负整数")
			}
			if n, e := strconv.ParseInt(string(number), 10, 64); e != nil || n < 0 {
				return Invalid("版本必须是非负整数")
			}
		}
	}
	for _, key := range []string{"product_id", "monthly_id", "template_id", "reference_product_id"} {
		if raw := body[key]; raw != nil {
			id, ok := raw.(string)
			valid := ok && UUIDPattern.MatchString(id)
			if !valid && ok && len(numericIDs) > 0 && numericIDs[0] {
				n, e := strconv.ParseUint(id, 10, 64)
				valid = e == nil && n > 0 && strconv.FormatUint(n, 10) == id
			}
			if !valid {
				return Invalid("商品或引用ID无效")
			}
		}
	}
	return nil
}

func BuildIdempotencyHash(method, canonicalPath, rawQuery string, body Object) string {
	uri := "/api/v1/screening/" + strings.Trim(canonicalPath, "/")
	rawQuery = strings.TrimPrefix(rawQuery, "?")
	if rawQuery != "" {
		uri += "?" + rawQuery
	}
	if method == "DELETE" {
		return SHA256Hex([]byte("DELETE " + uri))
	}
	return SHA256Hex(append([]byte(method+" "+uri+"\n"), Encoded(body)...))
}

func QueryPage(params url.Values) (int, int) {
	p, _ := strconv.Atoi(params.Get("page"))
	n, _ := strconv.Atoi(params.Get("page_size"))
	return NormalizeImportPage(p, n)
}

func CloneQuery(params url.Values) url.Values {
	out := url.Values{}
	for k, v := range params {
		out[k] = append([]string{}, v...)
	}
	return out
}
