package screening

import (
	domain "seller-ops/backend/internal/domain/selection/screening"
	"seller-ops/backend/internal/model"
	"strconv"
	"strings"
	"testing"
)

// TestReviewReasonAndNote 验证单条、批量、撤销及旧快照的原因和备注相互独立。
func TestReviewReasonAndNote(t *testing.T) {
	ctx, s, a, ws := reviewFixture(t)
	rows := []model.ScreeningItem{reviewItem(ws, 1, "", "pending", "Root:Leaf", 100), reviewItem(ws, 2, "", "pending", "Root:Leaf", 50)}
	rows[0].SourceData = encoded(Object{"review_reason": "再检查", "review_note": "旧备注"})
	seedScreeningItems(t, s.gormStore.DB(), rows)
	longNote := strings.Repeat("长", 10000)
	id := strconv.FormatUint(rows[0].ID, 10)
	for _, test := range []struct{ status, reason, note string }{{"excluded", "含电池", ""}, {"kept", "", "补充说明"}, {"excluded", "含电池", longNote}} {
		got, err := s.gormReviewProduct(ctx, a, id, parseReviewCommand(Object{"status": test.status, "reason": test.reason, "note": test.note}))
		if err != nil {
			t.Fatal(err)
		}
		if got["review_reason"] != test.reason || got["review_note"] != test.note {
			t.Fatalf("got %q / %q", got["review_reason"], got["review_note"])
		}
	}
	if _, err := s.gormPreviewBatch(ctx, a, parsePreviewBatchCommand(Object{"status": "excluded", "reason": strings.Repeat("因", 256), "product_ids": []string{id}, "overwrite": true})); err == nil {
		t.Fatal("accepted overlong batch reason")
	}
	target := strconv.FormatUint(rows[1].ID, 10)
	raw, err := s.gormPreviewBatch(ctx, a, parsePreviewBatchCommand(Object{"mode": "reference", "reference_product_id": id, "product_ids": []string{target}, "overwrite": true}))
	if err != nil {
		t.Fatal(err)
	}
	batch := raw.(*domain.ReviewBatchPayload)
	if batch.Reason != "含电池" || batch.Note != longNote {
		t.Fatal("reference lost fields")
	}
	if _, err = s.gormApplyBatch(ctx, a, batch.ID, false); err != nil {
		t.Fatal(err)
	}
	got, err := s.gormStore.Screening().GetByID(ctx, ws, rows[1].ID)
	if err != nil || got.ManualReason == nil || *got.ManualReason != "含电池" || got.ManualNote != longNote {
		t.Fatalf("apply: %v", err)
	}
	if _, err = s.gormApplyBatch(ctx, a, batch.ID, true); err != nil {
		t.Fatal(err)
	}
	got, err = s.gormStore.Screening().GetByID(ctx, ws, rows[1].ID)
	if err != nil || got.ManualReason != nil || got.ManualNote != "" {
		t.Fatalf("undo: %v", err)
	}
}
