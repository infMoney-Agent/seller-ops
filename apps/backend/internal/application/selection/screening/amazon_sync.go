package application

import (
	"context"
	"strings"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/screening"
	domaintranslate "seller-ops/backend/internal/domain/translate"
)

// FetchProductFromAmazon 按初筛商品 ID 从亚马逊采集资料，空值直接补齐并返回待确认差异。
func (s *Service) FetchProductFromAmazon(ctx context.Context, a domain.Identity, id string) (*domain.FetchAmazonProductResult, error) {
	return s.FetchProductFromAmazonWithSnapshot(ctx, a, id, nil)
}

// FetchProductFromAmazonWithSnapshot 支持优先解析浏览器扩展提交的页面 HTML 快照，未提供时回退服务端采集。
func (s *Service) FetchProductFromAmazonWithSnapshot(ctx context.Context, a domain.Identity, id string, snapshot *amazon.HTMLSnapshot) (*domain.FetchAmazonProductResult, error) {
	if s.amazonSource == nil {
		return nil, domain.Invalid("亚马逊采集服务尚未配置")
	}
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	wsID, _, asin, err := s.repo.GetProductASIN(ctx, a, id)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(asin) == "" {
		return nil, domain.Invalid("该商品缺少有效 ASIN，无法采集")
	}
	query := amazon.ProductQuery{
		WorkspaceID: wsID,
		Marketplace: "US",
		ASIN:        asin,
	}
	// 所有网络与浏览器采集或快照解析都在数据库事务之外执行
	var obs amazon.ProductObservation
	if snapshot != nil && strings.TrimSpace(snapshot.HTML) != "" {
		parser, ok := s.amazonSource.(amazon.SnapshotParserPort)
		if !ok {
			return nil, domain.Invalid("当前采集服务不支持扩展快照解析")
		}
		obs, err = parser.ParseProductSnapshot(ctx, query, *snapshot)
	} else {
		obs, err = s.amazonSource.FetchProduct(ctx, query)
	}
	if err != nil {
		return nil, mapAmazonSourceError(err)
	}
	if s.translator != nil && obs.Title != nil && domaintranslate.NeedsZhTranslation(*obs.Title) {
		if res, tErr := s.translator.TranslateToZh(ctx, strings.TrimSpace(*obs.Title)); tErr == nil && strings.TrimSpace(res.Text) != "" {
			zh := strings.TrimSpace(res.Text)
			obs.TitleZh = &zh
		} else if tErr != nil {
			obs.Warnings = append(obs.Warnings, "英文标题自动翻译未成功，已保留英文原文")
		}
	}
	return s.repo.ApplyAmazonProductAutoFill(ctx, a, id, obs, s.confirmSecret)
}

// ConfirmAmazonProductDiffs 校验签名确认凭证并按用户选择的字段核对旧值后写入初筛商品。
func (s *Service) ConfirmAmazonProductDiffs(ctx context.Context, a domain.Identity, id, confirmToken string, selectedFields []string) (*domain.ConfirmAmazonProductResult, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	if strings.TrimSpace(confirmToken) == "" {
		return nil, domain.Invalid("确认凭证不能为空")
	}
	if len(selectedFields) == 0 {
		return nil, domain.Invalid("请至少选择一个需要更新的字段")
	}
	return s.repo.ConfirmAmazonProductDiffs(ctx, a, id, confirmToken, selectedFields, s.confirmSecret)
}

// mapAmazonSourceError 将采集防腐层错误映射为初筛领域错误。
func mapAmazonSourceError(err error) error {
	switch amazon.CodeOf(err) {
	case amazon.ErrCodeUnsupportedMarketplace, amazon.ErrCodeIdentityMismatch:
		return domain.Invalid(err.Error())
	case amazon.ErrCodePayloadTooLarge:
		return domain.PayloadTooLarge(err.Error())
	case amazon.ErrCodeNotFound:
		return domain.NotFound(err.Error())
	case amazon.ErrCodeRateLimited:
		return domain.Conflict(err.Error())
	default:
		return domain.InternalFailure(err.Error())
	}
}
