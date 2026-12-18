package spreadsheet

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strings"

	"seller-ops/backend/internal/domain/selection/screening"
	"seller-ops/backend/internal/screening/data"
)

type importedColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Table string `json:"table"`
	Type  string `json:"type"`
}

var importedColumns = func() []importedColumn {
	var fields []importedColumn
	if err := json.Unmarshal(data.ImportColumns, &fields); err != nil {
		panic(err)
	}
	return fields
}()

var measurementNumber = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`)

// measurement 解析并换算尺寸（厘米）或重量（克）文本。
func measurement(text string, weight bool) []string {
	text = strings.ToLower(strings.TrimSpace(text))
	numbers := measurementNumber.FindAllString(text, -1)
	factor := "1"
	if weight {
		if len(numbers) != 1 {
			return nil
		}
		switch {
		case strings.Contains(text, "kg"), strings.Contains(text, "千克"):
			factor = "1000"
		case strings.Contains(text, "pound"), strings.Contains(text, "lb"):
			factor = "453.59237"
		case strings.Contains(text, "ounce"), strings.Contains(text, "oz"):
			factor = "28.349523125"
		case strings.Contains(text, "g"), strings.Contains(text, "克"):
		default:
			return nil
		}
	} else {
		if len(numbers) != 3 {
			return nil
		}
		switch {
		case strings.Contains(text, "cm"), strings.Contains(text, "厘米"):
		case strings.Contains(text, "inch"), strings.Contains(text, "inches"), strings.Contains(text, "英寸"), strings.HasSuffix(text, " in"):
			factor = "2.54"
		case strings.Contains(text, "mm"), strings.Contains(text, "毫米"):
			factor = "0.1"
		default:
			return nil
		}
	}
	multiplier, _ := new(big.Rat).SetString(factor)
	for i, n := range numbers {
		v, ok := new(big.Rat).SetString(n)
		if !ok {
			return nil
		}
		numbers[i] = new(big.Rat).Mul(v, multiplier).FloatString(6)
	}
	return numbers
}

// sourceDecimal 将来源数值或百分比文本解析为标准十进制字符串。
func sourceDecimal(value any, percent bool) any {
	text := strings.TrimSpace(domain.Str(value))
	text = strings.ReplaceAll(strings.ReplaceAll(text, ",", ""), "$", "")
	hasPercent := strings.HasSuffix(text, "%")
	text = strings.TrimSuffix(text, "%")
	valueRat, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil
	}
	if !percent && valueRat.Sign() < 0 {
		return nil
	}
	if hasPercent {
		valueRat.Quo(valueRat, big.NewRat(100, 1))
	}
	if new(big.Rat).Abs(valueRat).Cmp(big.NewRat(1000000000000, 1)) >= 0 {
		return nil
	}
	return valueRat.FloatString(6)
}

// normalizeImportedColumns 归一化导入明细中的数值、尺寸与重量列。
func normalizeImportedColumns(n domain.Object) {
	for _, field := range importedColumns {
		if strings.HasPrefix(field.Type, "numeric") {
			n[field.Key] = sourceDecimal(n[field.Key], field.Key == "imported_gross_margin_rate")
		}
	}
	for _, target := range []struct{ raw, original, prefix string }{{"product_dimensions", "product_dimensions_original", "product"}, {"package_dimensions", "package_dimensions_original", "package"}} {
		values := measurement(domain.Str(n[target.raw]), false)
		if values == nil {
			values = measurement(domain.Str(n[target.original]), false)
		}
		if len(values) == 3 {
			for i, axis := range []string{"length", "width", "height"} {
				key := target.prefix + "_" + axis + "_cm"
				if n[key] == nil || domain.Str(n[key]) == "" {
					n[key] = values[i]
				}
			}
		}
	}
	for _, target := range []struct{ raw, original, key string }{{"product_weight_converted", "product_weight_original", "weight_g"}, {"package_weight_converted", "package_weight_original", "package_weight_g"}} {
		if n[target.key] != nil && domain.Str(n[target.key]) != "" {
			continue
		}
		values := measurement(domain.Str(n[target.raw]), true)
		if values == nil {
			values = measurement(domain.Str(n[target.original]), true)
		}
		if len(values) == 1 {
			n[target.key] = values[0]
		}
	}
}
