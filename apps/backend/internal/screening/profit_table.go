package screening

import (
	"context"
	"math/big"
	"net/url"
	"strings"
)

func (s *service) profitProductsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	return s.gormProfitProductsUsecase(ctx, a, params)
}

func populateProfitRows(items []Object) {
	for _, item := range items {
		in := profitRowInputs(item)
		out, err := calculateProductProfit(in, item)
		if err != nil {
			out = Object{"state": "incomplete", "missing": []string{}, "formula_version": formulaVersion}
			item["calculation_error"] = err.Error()
		}
		item["draft_inputs"] = in
		item["preview_output"] = out
		delete(item, "machine_evidence")
		delete(item, "machine_reasons")
	}
}

func profitRowInputs(item Object) Object {
	in := Object{"name": "基准", "fee_source": "", "note": "", "supplier_url": "", "monthly_units": nil, "freight_rate_cny_per_kg": nil, "volumetric_divisor_cm3_per_kg": nil, "commission_mode": nil, "commission_category": nil, "storage_mode": nil, "storage_days": nil, "storage_month": nil}
	for _, key := range profitFields {
		in[key] = nil
	}
	scenario, _ := item["scenario"].(map[string]any)
	saved, _ := scenario["inputs"].(map[string]any)
	for key := range in {
		if value, present := saved[key]; present {
			in[key] = value
		}
	}
	if str(in["sale_price_usd"]) == "" {
		in["sale_price_usd"] = item["price_usd"]
	}
	fees, _ := item["imported_fees"].(map[string]any)
	if str(in["fba_fee_usd"]) == "" {
		in["fba_fee_usd"] = fees["fba_fee_usd"]
	}
	if str(in["supplier_url"]) == "" && validateProfitExtras(Object{"supplier_url": in["note"]}) == nil {
		in["supplier_url"] = str(in["note"])
	}
	for _, key := range append(append([]string{}, profitFields...), freightFields...) {
		if text, ok := in[key].(string); ok && strings.Contains(text, ".") {
			in[key] = strings.TrimRight(strings.TrimRight(text, "0"), ".")
		}
	}
	return in
}

func profitRowSortValue(item Object, key string) *big.Rat {
	input, _ := item["draft_inputs"].(map[string]any)
	output, _ := item["preview_output"].(map[string]any)
	var value any
	switch key {
	case "profit_cny", "margin":
		if output["state"] != "complete" {
			return nil
		}
		value = output[key]
	case "volumetric_weight_kg", "billable_weight_kg", "commission_usd":
		value = output[key]
	default:
		value = input[key]
	}
	n, ok := new(big.Rat).SetString(str(value))
	if !ok {
		return nil
	}
	return n
}
