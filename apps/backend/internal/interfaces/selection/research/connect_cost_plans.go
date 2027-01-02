package interfaces

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
	researchv1 "seller-ops/contracts/sellerops/research/v1"
)

// fromProtoCostPlanInput 将 Proto 协议成本方案输入参数转换为领域结构。
func fromProtoCostPlanInput(m *researchv1.CostPlanInput) domain.CostPlanInput {
	if m == nil {
		return domain.CostPlanInput{}
	}
	comps := make([]domain.CostComponent, len(m.Components))
	for i, c := range m.Components {
		comps[i] = domain.CostComponent{
			Name:        c.GetName(),
			UnitWeightG: c.GetUnitWeightG(),
			Quantity:    c.GetQuantity(),
			UnitCostCNY: c.GetUnitCostCny(),
		}
	}
	channels := make([]domain.ShippingChannelInput, len(m.ShippingChannels))
	for i, ch := range m.ShippingChannels {
		channels[i] = domain.ShippingChannelInput{
			Name:             ch.GetName(),
			TransitDays:      ch.GetTransitDays(),
			VolumetricFactor: ch.GetVolumetricFactor(),
			RateCNYPerKg:     ch.GetRateCnyPerKg(),
			Selected:         ch.GetSelected(),
		}
	}
	return domain.CostPlanInput{
		Name:                   m.GetName(),
		Notes:                  m.GetNotes(),
		IsActive:               m.GetIsActive(),
		PackQty:                m.GetPackQty(),
		Components:             comps,
		UnitWeightOverrideG:    m.UnitWeightOverrideG,
		UnitLengthCM:           m.GetUnitLengthCm(),
		UnitWidthCM:            m.GetUnitWidthCm(),
		UnitHeightCM:           m.GetUnitHeightCm(),
		CartonLayersL:          m.GetCartonLayersL(),
		CartonLayersW:          m.GetCartonLayersW(),
		CartonLayersH:          m.GetCartonLayersH(),
		UnitsPerCartonOverride: m.UnitsPerCartonOverride,
		CartonLengthCM:         m.GetCartonLengthCm(),
		CartonWidthCM:          m.GetCartonWidthCm(),
		CartonHeightCM:         m.GetCartonHeightCm(),
		CartonTareWeightKg:     m.GetCartonTareWeightKg(),
		CartonCount:            m.GetCartonCount(),
		ShippingChannels:       channels,
		SellPriceUSD:           m.GetSellPriceUsd(),
		CouponUSD:              m.GetCouponUsd(),
		ExchangeRate:           m.GetExchangeRate(),
		PurchaseCostCNY:        m.GetPurchaseCostCny(),
		PackagingCostCNY:       m.GetPackagingCostCny(),
		OtherLandedCNY:         m.GetOtherLandedCny(),
		FBAFeeOverrideUSD:      m.FbaFeeOverrideUsd,
		StorageSeason:          m.GetStorageSeason(),
		StorageDays:            m.GetStorageDays(),
		StorageFeeOverrideUSD:  m.StorageFeeOverrideUsd,
		InboundPlacementUSD:    m.GetInboundPlacementUsd(),
		ReferralFeePct:         m.GetReferralFeePct(),
		AdAcosPct:              m.GetAdAcosPct(),
		ReturnRatePct:          m.GetReturnRatePct(),
		OtherUSD:               m.GetOtherUsd(),
	}
}

// toProtoCostPlanInput 将领域成本方案输入参数转换为 Proto 协议结构。
func toProtoCostPlanInput(in domain.CostPlanInput) *researchv1.CostPlanInput {
	comps := make([]*researchv1.CostComponent, len(in.Components))
	for i, c := range in.Components {
		comps[i] = &researchv1.CostComponent{
			Name:        c.Name,
			UnitWeightG: c.UnitWeightG,
			Quantity:    c.Quantity,
			UnitCostCny: c.UnitCostCNY,
		}
	}
	channels := make([]*researchv1.ShippingChannelInput, len(in.ShippingChannels))
	for i, ch := range in.ShippingChannels {
		channels[i] = &researchv1.ShippingChannelInput{
			Name:             ch.Name,
			TransitDays:      ch.TransitDays,
			VolumetricFactor: ch.VolumetricFactor,
			RateCnyPerKg:     ch.RateCNYPerKg,
			Selected:         ch.Selected,
		}
	}
	return &researchv1.CostPlanInput{
		Name:                   in.Name,
		Notes:                  in.Notes,
		IsActive:               in.IsActive,
		PackQty:                in.PackQty,
		Components:             comps,
		UnitWeightOverrideG:    in.UnitWeightOverrideG,
		UnitLengthCm:           in.UnitLengthCM,
		UnitWidthCm:            in.UnitWidthCM,
		UnitHeightCm:           in.UnitHeightCM,
		CartonLayersL:          in.CartonLayersL,
		CartonLayersW:          in.CartonLayersW,
		CartonLayersH:          in.CartonLayersH,
		UnitsPerCartonOverride: in.UnitsPerCartonOverride,
		CartonLengthCm:         in.CartonLengthCM,
		CartonWidthCm:          in.CartonWidthCM,
		CartonHeightCm:         in.CartonHeightCM,
		CartonTareWeightKg:     in.CartonTareWeightKg,
		CartonCount:            in.CartonCount,
		ShippingChannels:       channels,
		SellPriceUsd:           in.SellPriceUSD,
		CouponUsd:              in.CouponUSD,
		ExchangeRate:           in.ExchangeRate,
		PurchaseCostCny:        in.PurchaseCostCNY,
		PackagingCostCny:       in.PackagingCostCNY,
		OtherLandedCny:         in.OtherLandedCNY,
		FbaFeeOverrideUsd:      in.FBAFeeOverrideUSD,
		StorageSeason:          in.StorageSeason,
		StorageDays:            in.StorageDays,
		StorageFeeOverrideUsd:  in.StorageFeeOverrideUSD,
		InboundPlacementUsd:    in.InboundPlacementUSD,
		ReferralFeePct:         in.ReferralFeePct,
		AdAcosPct:              in.AdAcosPct,
		ReturnRatePct:          in.ReturnRatePct,
		OtherUsd:               in.OtherUSD,
	}
}

// toProtoCostPlanComputed 将领域成本方案computed转换为 Proto 协议结构。
func toProtoCostPlanComputed(c domain.CostPlanComputed) *researchv1.CostPlanComputed {
	channels := make([]*researchv1.ShippingChannelComputed, len(c.ShippingChannels))
	for i, ch := range c.ShippingChannels {
		channels[i] = &researchv1.ShippingChannelComputed{
			Name:                     ch.Name,
			TransitDays:              ch.TransitDays,
			VolumetricFactor:         ch.VolumetricFactor,
			RateCnyPerKg:             ch.RateCNYPerKg,
			Selected:                 ch.Selected,
			CartonVolumetricWeightKg: ch.CartonVolumetricWeightKg,
			CartonBillableWeightKg:   ch.CartonBillableWeightKg,
			TotalBillableWeightKg:    ch.TotalBillableWeightKg,
			TotalFreightCny:          ch.TotalFreightCNY,
			UnitFreightCny:           ch.UnitFreightCNY,
		}
	}
	return &researchv1.CostPlanComputed{
		UnitWeightG:             c.UnitWeightG,
		ComponentsCostCny:       c.ComponentsCostCNY,
		UnitLengthIn:            c.UnitLengthIn,
		UnitWidthIn:             c.UnitWidthIn,
		UnitHeightIn:            c.UnitHeightIn,
		UnitVolumeFt3:           c.UnitVolumeFt3,
		FbaSizeTier:             c.FBASizeTier,
		FbaWeightBracket:        c.FBAWeightBracket,
		FbaActualWeightLb:       c.FBAActualWeightLb,
		FbaVolumetricWeightLb:   c.FBAVolumetricWeightL,
		FbaBillableWeightLb:     c.FBABillableWeightLb,
		FbaBillableWeightG:      c.FBABillableWeightG,
		FbaFulfillmentFeeUsd:    c.FBAFulfillmentFeeUSD,
		FbaFeeIsOverride:        c.FBAFeeIsOverride,
		FbaStorageFeeUsd:        c.FBAStorageFeeUSD,
		StorageFeeIsOverride:    c.StorageFeeIsOverride,
		FbaTotalUsd:             c.FBATotalUSD,
		UnitsPerCarton:          c.UnitsPerCarton,
		TotalUnits:              c.TotalUnits,
		CartonVolumeCbm:         c.CartonVolumeCBM,
		CartonGrossWeightKg:     c.CartonGrossWeightKg,
		ShippingChannels:        channels,
		SelectedChannelName:     c.SelectedChannelName,
		SelectedUnitFreightCny:  c.SelectedUnitFreightCNY,
		SelectedTotalFreightCny: c.SelectedTotalFreightCN,
		NetRevenueUsd:           c.NetRevenueUSD,
		UnitEquivPriceUsd:       c.UnitEquivPriceUSD,
		ProductAndPkgUsd:        c.ProductAndPkgUSD,
		FirstLegUsd:             c.FirstLegUSD,
		LandedCostUsd:           c.LandedCostUSD,
		ReferralFeeUsd:          c.ReferralFeeUSD,
		AdCostUsd:               c.AdCostUSD,
		ReturnLossUsd:           c.ReturnLossUSD,
		TotalCostUsd:            c.TotalCostUSD,
		NetProfitUsd:            c.NetProfitUSD,
		NetProfitCny:            c.NetProfitCNY,
		NetMarginPct:            c.NetMarginPct,
		RoiPct:                  c.ROIPct,
		BreakevenAcosPct:        c.BreakevenAcosPct,
		BreakevenPriceUsd:       c.BreakevenPriceUS,
		BatchTotalInvestmentCny: c.BatchTotalInvestmentCNY,
		BatchTotalProfitCny:     c.BatchTotalProfitCNY,
	}
}

// toProtoCostPlan 将领域成本方案转换为 Proto 协议结构。
func toProtoCostPlan(p application.CostPlanDTO) *researchv1.CostPlan {
	var gid uint64
	if p.TargetGroupID != nil {
		gid = *p.TargetGroupID
	}
	return &researchv1.CostPlan{OwnerResearchId: p.OwnerResearchID, SnapshotAsin: p.SnapshotASIN, TargetGroupId: gid, BenchmarkSnapshot: p.BenchmarkSnapshot,
		Id:        p.ID,
		SortOrder: p.SortOrder,
		Input:     toProtoCostPlanInput(p.Input),
		Computed:  toProtoCostPlanComputed(p.Computed),
		CreatedAt: timestamppb.New(p.CreatedAt.UTC()),
		UpdatedAt: timestamppb.New(p.UpdatedAt.UTC()),
	}
}

// toProtoCostPlanSummary 将领域成本方案汇总摘要转换为 Proto 协议结构。
func toProtoCostPlanSummary(s *application.CostPlanSummaryDTO) *researchv1.CostPlanSummary {
	if s == nil {
		return nil
	}
	return &researchv1.CostPlanSummary{
		Id:           s.ID,
		Name:         s.Name,
		SellPriceUsd: s.SellPriceUSD,
		NetProfitUsd: s.NetProfitUSD,
		NetMarginPct: s.NetMarginPct,
		RoiPct:       s.ROIPct,
		FbaSizeTier:  s.FBASizeTier,
		UpdatedAt:    timestamppb.New(s.UpdatedAt.UTC()),
	}
}

// SaveCostPlan 保存成本方案。
func (h *ConnectHandler) SaveCostPlan(ctx context.Context, req *connect.Request[researchv1.SaveCostPlanRequest]) (*connect.Response[researchv1.SaveCostPlanResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	out, err := h.svc.SaveCostPlan(ctx, actor, application.SaveCostPlanInput{AnalysisASIN: req.Msg.AnalysisAsin, TargetGroupID: req.Msg.TargetGroupId, UpdateBenchmark: req.Msg.UpdateBenchmark,
		Meta:   extractMeta(req.Msg.Meta),
		PlanID: req.Msg.PlanId,
		Input:  fromProtoCostPlanInput(req.Msg.Input),
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.SaveCostPlanResponse{
		Result: toProtoMutationResult(&out.Result),
		Plan:   toProtoCostPlan(out.Plan),
	}), nil
}

// DeleteCostPlan 删除成本方案。
func (h *ConnectHandler) DeleteCostPlan(ctx context.Context, req *connect.Request[researchv1.DeleteCostPlanRequest]) (*connect.Response[researchv1.DeleteCostPlanResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.DeleteCostPlan(ctx, actor, application.DeleteCostPlanInput{
		Meta:   extractMeta(req.Msg.Meta),
		PlanID: req.Msg.PlanId,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.DeleteCostPlanResponse{
		Result: toProtoMutationResult(res),
	}), nil
}

// SetActiveCostPlan 设置当前启用成本方案。
func (h *ConnectHandler) SetActiveCostPlan(ctx context.Context, req *connect.Request[researchv1.SetActiveCostPlanRequest]) (*connect.Response[researchv1.SetActiveCostPlanResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.SetActiveCostPlan(ctx, actor, application.SetActiveCostPlanInput{
		Meta:   extractMeta(req.Msg.Meta),
		PlanID: req.Msg.PlanId,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.SetActiveCostPlanResponse{
		Result: toProtoMutationResult(res),
	}), nil
}
