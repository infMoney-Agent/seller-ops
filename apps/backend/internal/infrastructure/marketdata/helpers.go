package marketdata

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"

	"github.com/go-sql-driver/mysql"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	md "seller-ops/backend/internal/domain/marketdata"
	"seller-ops/backend/internal/domain/selection/research"
)

const batchChunkSize = 500

// isMySQLDuplicate 判断错误是否为 MySQL 唯一索引冲突。
func isMySQLDuplicate(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number == 1062
	}
	return false
}

// translateErr 将底层数据库错误翻译为领域语义错误。
func translateErr(err error) error {
	if err == nil {
		return nil
	}
	var de *domain.Error
	if errors.As(err, &de) {
		return de
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.NotFound("记录不存在")
	}
	if isMySQLDuplicate(err) {
		return domain.Aborted(domain.ReasonPreviewStale, "并发写入冲突，请重试", nil)
	}
	return domain.Internal("数据库操作失败", err)
}

// decimalFloatToMinor 将保留两位小数的浮点数无损转换为整数分值。
func decimalFloatToMinor(v float64) (int64, bool) {
	r, ok := new(big.Rat).SetString(fmt.Sprintf("%.2f", v))
	if !ok {
		return 0, false
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(100, 1))
	half := big.NewRat(1, 2)
	if scaled.Sign() >= 0 {
		scaled.Add(scaled, half)
	} else {
		scaled.Sub(scaled, half)
	}
	q := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	if !q.IsInt64() {
		return 0, false
	}
	return q.Int64(), true
}

// chunkStrings 将字符串切片按固定批次大小分块。
func chunkStrings(in []string, size int) [][]string {
	if len(in) == 0 {
		return nil
	}
	out := make([][]string, 0, (len(in)+size-1)/size)
	for i := 0; i < len(in); i += size {
		end := i + size
		if end > len(in) {
			end = len(in)
		}
		out = append(out, in[i:end])
	}
	return out
}

// chunkUint64s 将 uint64 切片按固定批次大小分块。
func chunkUint64s(in []uint64, size int) [][]uint64 {
	if len(in) == 0 {
		return nil
	}
	out := make([][]uint64, 0, (len(in)+size-1)/size)
	for i := 0; i < len(in); i += size {
		end := i + size
		if end > len(in) {
			end = len(in)
		}
		out = append(out, in[i:end])
	}
	return out
}

// decodeProvenance 解码字段溯源 JSON。
func decodeProvenance(raw datatypes.JSON) md.FieldProvenanceMap {
	out := md.FieldProvenanceMap{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// encodeProvenance 编码字段溯源 JSON。
func encodeProvenance(m md.FieldProvenanceMap) datatypes.JSON {
	if m == nil {
		return datatypes.JSON([]byte("{}"))
	}
	b, err := json.Marshal(m)
	if err != nil {
		return datatypes.JSON([]byte("{}"))
	}
	return datatypes.JSON(b)
}
