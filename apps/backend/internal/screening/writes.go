package screening

import (
	"context"
	"regexp"
)

const goEngine = "go-v1"

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var asinPattern = regexp.MustCompile(`^[A-Z0-9]{10}$`)
var parameterColumns = []string{"parent_asin", "material", "product_length_cm", "product_width_cm", "product_height_cm", "weight_g", "package_weight_g", "package_length_cm", "package_width_cm", "package_height_cm", "units_per_pack", "carton_units", "carton_weight_g", "carton_length_cm", "carton_width_cm", "carton_height_cm"}
var decimalPattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,6})?$`)

func (s *service) reviewProduct(ctx context.Context, a identity, id string, cmd ReviewProductCommand) (Object, error) {
	return s.gormReviewProduct(ctx, a, id, cmd)
}

func (s *service) updateProductCategory(ctx context.Context, a identity, id string, cmd UpdateCategoryCommand) (Object, error) {
	return s.gormUpdateProductCategory(ctx, a, id, cmd)
}

func (s *service) updateProductParameters(ctx context.Context, a identity, id string, cmd UpdateParametersCommand) (Object, error) {
	return s.gormUpdateProductParameters(ctx, a, id, cmd)
}

func (s *service) calculateProfit(ctx context.Context, a identity, cmd CalculateProfitCommand) (*ProfitCalculationResult, error) {
	return s.gormCalculateProfit(ctx, a, cmd)
}

func (s *service) saveProfit(ctx context.Context, a identity, id string, cmd SaveProfitScenarioCommand) (*SavedProfitScenario, error) {
	return s.gormSaveProfit(ctx, a, id, cmd)
}

func (s *service) createConfig(ctx context.Context, a identity, cmd CreateConfigCommand) (*ConfigRecord, error) {
	return s.gormCreateConfig(ctx, a, cmd)
}
